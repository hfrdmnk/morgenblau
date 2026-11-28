package database

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"morgenblau/internal/database/db"
)

func TestFeedEntryOpensBelongToTheReaderWhoFollowsTheFeedAndCountFromTheNextDay(t *testing.T) {
	conn, q := entryOpensFixture(t)
	ctx := context.Background()
	yesterday, today := "2026-11-27T20:00:00Z", "2026-11-28T09:00:00Z"

	for _, open := range []struct {
		did, at string
		want    int64
	}{
		{"did:plc:alice", yesterday, 1},
		{"did:plc:alice", today, 1},
		{"did:plc:carol", today, 1},
		{"did:plc:bob", yesterday, 0},
	} {
		affected, err := q.MarkFeedEntryOpened(ctx, db.MarkFeedEntryOpenedParams{Did: open.did, EntrySlug: "post", OpenedAt: open.at})
		if err != nil {
			t.Fatal(err)
		}
		if affected != open.want {
			t.Errorf("%s opening a post = %d rows, want %d", open.did, affected, open.want)
		}
	}
	var first string
	if err := conn.QueryRow(`SELECT opened_at FROM entry_opens WHERE did = 'did:plc:alice'`).Scan(&first); err != nil || first != yesterday {
		t.Errorf("alice's open = %q (%v), want the first open %s", first, err, yesterday)
	}

	for did, want := range map[string]bool{"did:plc:alice": true, "did:plc:carol": false} {
		rows, err := q.ListCatchupCandidatesForUser(ctx, db.ListCatchupCandidatesForUserParams{
			Did: did, Since: "2026-11-21T00:00:00Z", Until: "2026-11-28T00:00:00Z", FrequencySince: "2026-08-01T00:00:00Z",
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].Opened != want {
			t.Errorf("%s catchup = %+v, want one post with opened %v", did, rows, want)
		}
	}
}

func TestFeedEntryOpensGoWithTheirEntry(t *testing.T) {
	conn, q := entryOpensFixture(t)
	ctx := context.Background()
	if _, err := q.MarkFeedEntryOpened(ctx, db.MarkFeedEntryOpenedParams{Did: "did:plc:alice", EntrySlug: "post", OpenedAt: "2026-11-27T20:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if got := countOpens(t, conn); got != 1 {
		t.Fatalf("opens before delete = %d, want 1", got)
	}
	if err := q.DeleteFeedEntry(ctx, db.DeleteFeedEntryParams{FeedUrl: entryOpensFeed, Guid: "post"}); err != nil {
		t.Fatal(err)
	}
	if got := countOpens(t, conn); got != 0 {
		t.Errorf("opens after the entry left the feed = %d, want 0", got)
	}

	seedOpenedEntry(t, q, "later")
	if _, err := q.MarkFeedEntryOpened(ctx, db.MarkFeedEntryOpenedParams{Did: "did:plc:alice", EntrySlug: "later", OpenedAt: "2026-11-27T20:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	for _, did := range []string{"did:plc:alice", "did:plc:carol"} {
		if err := q.DeleteUserSubscription(ctx, db.DeleteUserSubscriptionParams{Did: did, Rkey: "example"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := conn.Exec(`DELETE FROM feeds WHERE feed_url = ?`, entryOpensFeed); err != nil {
		t.Fatal(err)
	}
	if got := countOpens(t, conn); got != 0 {
		t.Errorf("opens after the feed was swept = %d, want 0", got)
	}
}

const entryOpensFeed = "https://news.example.com/feed"

func entryOpensFixture(t *testing.T) (*sql.DB, *db.Queries) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "opens.db")
	runGoose(t, path, "up")
	conn := openMigrationDB(t, path)
	q := db.New(conn)
	ctx := context.Background()
	now := "2026-11-28T12:00:00Z"
	if err := q.UpsertFeed(ctx, db.UpsertFeedParams{FeedUrl: entryOpensFeed, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	for _, did := range []string{"did:plc:alice", "did:plc:carol"} {
		if err := q.UpsertUserSubscription(ctx, db.UpsertUserSubscriptionParams{
			Did: did, Rkey: "example", FeedUrl: entryOpensFeed,
			AtUri: "at://" + did + "/blue.morgen.feed.subscription/example", CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	seedOpenedEntry(t, q, "post")
	return conn, q
}

func seedOpenedEntry(t *testing.T, q *db.Queries, guid string) {
	t.Helper()
	if err := q.UpsertFeedEntry(context.Background(), db.UpsertFeedEntryParams{
		FeedUrl: entryOpensFeed, Guid: guid, EntrySlug: guid, Url: "https://news.example.com/" + guid, ContentType: "blogpost",
		PublishedAt: "2026-11-26T08:00:00Z", FetchedAt: "2026-11-28T12:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
}

func countOpens(t *testing.T, conn *sql.DB) int {
	t.Helper()
	var count int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM entry_opens`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}
