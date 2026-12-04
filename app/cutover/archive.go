package cutover

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
)

type Imported struct {
	Table   string
	Read    int
	Written int
	Skipped map[string]int
}

func (i *Imported) skip(reason string) {
	if i.Skipped == nil {
		i.Skipped = map[string]int{}
	}
	i.Skipped[reason]++
}

type Readers map[string]int64

var migrated = []string{
	"user_settings", "feeds", "feed_entries", "user_subscriptions", "user_saves", "entry_opens",
	"web_sources", "web_source_aliases", "web_source_items", "web_source_polls", "web_source_repairs", "web_model_spend",
}

var dropped = map[string]string{
	"oauth_sessions":      "readers sign in again: the session format and its keys change",
	"oauth_auth_requests": "sign-ins in flight expire within minutes",
	"video_transcripts":   "a caption cache the reader fetches again when a video opens",
	"goose_db_version":    "app/'s migration bookkeeping; Postgres has its own",
}

func droppedReason(table string) (string, bool) {
	if strings.HasPrefix(table, "_litestream_") {
		return "Litestream-only replication state", true
	}
	reason, ok := dropped[table]
	return reason, ok
}

func Open(path string) (*db.DB, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(absolute); err != nil {
		return nil, fmt.Errorf("read the archive: %w", err)
	}
	if wal, err := os.Stat(absolute + "-wal"); err == nil && wal.Size() > 0 {
		return nil, fmt.Errorf("%s-wal holds writes the archive file lacks; copy the database into one file with `litestream restore` or sqlite3 `.backup` and import that", absolute)
	}
	return db.Open(db.Config{URL: "sqlite:file:" + absolute + "?immutable=1"}, sqlite.Driver)
}

func Inventory(ctx context.Context, source *db.DB, alsoMigrated []string) ([]Imported, error) {
	tables, err := db.Select[string](source.Context(ctx), "select name from sqlite_master where type = 'table' and name not like 'sqlite_%' order by name")
	if err != nil {
		return nil, err
	}
	var report []Imported
	var unknown []string
	for _, table := range tables {
		if slices.Contains(migrated, table) || slices.Contains(alsoMigrated, table) {
			continue
		}
		reason, ok := droppedReason(table)
		if !ok {
			unknown = append(unknown, table)
			continue
		}
		rows, err := db.SelectOne[int](source.Context(ctx), `select count(*) from "`+table+`"`)
		if err != nil {
			return nil, err
		}
		report = append(report, Imported{Table: table, Read: rows, Skipped: map[string]int{"dropped: " + reason: rows}})
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("the archive has tables this import does not know: %s; decide whether to migrate or drop them before the cutover", strings.Join(unknown, ", "))
	}
	return report, nil
}

func ImportReaders(ctx context.Context, source *db.DB, owners map[string]time.Time) (Readers, []Imported, error) {
	type activity struct {
		DID string `db:"did"`
		At  string
	}
	seen, err := db.Select[activity](source.Context(ctx), `
		select did, updated_at as at from user_settings
		union all select did, created_at from user_subscriptions
		union all select did, created_at from user_saves
		union all select did, opened_at from entry_opens
		union all select created_by_did, created_at from web_sources
		union all select anchored_by_did, coalesce(anchored_at, created_at) from web_sources where anchored_by_did is not null
		union all select did, updated_at from oauth_sessions`)
	if err != nil {
		return nil, nil, err
	}
	since := map[string]time.Time{}
	for did, at := range owners {
		since[did] = at
	}
	for _, a := range seen {
		var c converter
		at := c.at("first activity", a.At)
		if err := c.row("readers", a.DID); err != nil {
			return nil, nil, err
		}
		if first, ok := since[a.DID]; !ok || at.Before(first) {
			since[a.DID] = at
		}
	}

	type setting struct {
		DID             string `db:"did"`
		PublicFollowing int64
	}
	settings, err := db.Select[setting](source.Context(ctx), "select did, public_following from user_settings")
	if err != nil {
		return nil, nil, err
	}
	public := map[string]bool{}
	for _, s := range settings {
		public[s.DID] = s.PublicFollowing == 1
	}

	dids := make([]string, 0, len(since))
	for did := range since {
		dids = append(dids, did)
	}
	sort.Strings(dids)
	rows := make([]db.Values, len(dids))
	for i, did := range dids {
		rows[i] = db.Values{"did": did, "public_following": public[did], "created_at": since[did], "updated_at": since[did]}
	}
	if err := insert(ctx, "users", rows); err != nil {
		return nil, nil, err
	}

	type user struct {
		ID  int64
		DID string `db:"did"`
	}
	readers := Readers{}
	if len(dids) > 0 {
		users, err := db.Table("users").Select("id", "did").WhereIn("did", dids).Get[user](ctx)
		if err != nil {
			return nil, nil, err
		}
		for _, u := range users {
			readers[u.DID] = u.ID
		}
	}
	return readers, []Imported{
		{Table: "users (one per did)", Read: len(dids), Written: len(rows)},
		{Table: "user_settings → users.public_following", Read: len(settings), Written: len(settings)},
	}, nil
}

func (r Readers) id(did string) (int64, error) {
	id, ok := r[did]
	if !ok {
		return 0, errors.New("no reader for " + did)
	}
	return id, nil
}

func chunks(rows []db.Values) iter.Seq[[]db.Values] {
	return slices.Chunk(rows, 500)
}

func insert(ctx context.Context, table string, rows []db.Values) error {
	for chunk := range chunks(rows) {
		if err := db.Table(table).Insert(ctx, chunk...); err != nil {
			return fmt.Errorf("insert into %s: %w", table, err)
		}
	}
	return nil
}

func ResetSequences(ctx context.Context) error {
	for _, table := range []string{"feed_entries", "web_source_polls", "web_source_repairs", "web_model_spend"} {
		if _, err := db.SelectOne[int64](ctx, "select setval(pg_get_serial_sequence(?, 'id'), coalesce(max(id), 0) + 1, false) from "+table, table); err != nil {
			return fmt.Errorf("reset the %s sequence: %w", table, err)
		}
	}
	return nil
}
