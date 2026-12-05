package newsletters

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/httpclient"
	"go.laravel.com/str"
)

var ErrUnsubscribeRefused = errors.New("the newsletter did not confirm the unsubscribe")

const (
	MaxTagLength       = 64
	MaxSaveTags        = 10
	unsubscribeTimeout = 30 * time.Second
)

type sourceRow struct {
	ID              string            `db:"id"`
	Title           string            `db:"title"`
	SenderName      *string           `db:"sender_name"`
	SenderAddress   string            `db:"sender_address"`
	Status          string            `db:"status"`
	IsPrimary       bool              `db:"is_primary"`
	Tags            db.JSON[[]string] `db:"tags"`
	UnsubscribeURL  *string           `db:"unsubscribe_url"`
	FirstReceivedAt *time.Time        `db:"first_received_at"`
	LastReceivedAt  *time.Time        `db:"last_received_at"`
	LatestEntrySlug *string           `db:"latest_entry_slug"`
	IssueCount      int64             `db:"issue_count"`
	SavedCount      int64             `db:"saved_count"`
	Count7d         int64             `db:"count_7d"`
	Count28d        int64             `db:"count_28d"`
	Count56d        int64             `db:"count_56d"`
	Count84d        int64             `db:"count_84d"`
}

func ListSources(ctx context.Context, userID int64) (SourceGroups, error) {
	rows, err := sourcesWithStats(ctx, userID).OrderByRaw("lower(s.title), s.id").Get[sourceRow](ctx)
	if err != nil {
		return SourceGroups{}, err
	}
	now := date.Now(ctx)
	groups := SourceGroups{Active: []Source{}, Stopped: []Source{}}
	for _, row := range rows {
		source := row.source(now)
		if source.Status == SourceStopped {
			groups.Stopped = append(groups.Stopped, source)
		} else {
			groups.Active = append(groups.Active, source)
		}
	}
	return groups, nil
}

func FindSource(ctx context.Context, userID int64, id string) (Source, error) {
	row, err := sourcesWithStats(ctx, userID).WhereEq("s.id", id).First[sourceRow](ctx)
	if db.IsNotFound(err) {
		return Source{}, ErrNotFound
	}
	if err != nil {
		return Source{}, err
	}
	return row.source(date.Now(ctx)), nil
}

func UpdateSource(ctx context.Context, userID int64, id string, patch SourcePatch) (Source, error) {
	values := db.Values{"updated_at": date.Now(ctx)}
	if patch.Title != nil {
		title := strings.TrimSpace(*patch.Title)
		if title == "" {
			return Source{}, ErrInvalid
		}
		values["title"] = title
	}
	if patch.Primary != nil {
		values["is_primary"] = *patch.Primary
	}
	if patch.Tags != nil {
		tags, err := cleanTags(*patch.Tags)
		if err != nil {
			return Source{}, err
		}
		values["tags"] = db.NewJSON(tags)
	}
	updated, err := liveSource(userID, id).Update(ctx, values)
	if err != nil {
		return Source{}, err
	}
	if updated == 0 {
		return Source{}, ErrNotFound
	}
	return FindSource(ctx, userID, id)
}

func StopSource(ctx context.Context, userID int64, id string) (Source, error) {
	err := db.Transaction(ctx, func(ctx context.Context) error {
		updated, err := liveSource(userID, id).Update(ctx, db.Values{"status": SourceStopped, "updated_at": date.Now(ctx)})
		if err != nil {
			return err
		}
		if updated == 0 {
			return ErrNotFound
		}
		return deleteUnsavedMessages(ctx, userID, id)
	})
	if err != nil {
		return Source{}, err
	}
	return FindSource(ctx, userID, id)
}

func EnableSource(ctx context.Context, userID int64, id string) (Source, error) {
	now := date.Now(ctx)
	updated, err := liveSource(userID, id).Update(ctx, db.Values{"status": SourceActive, "accept_after": now, "updated_at": now})
	if err != nil {
		return Source{}, err
	}
	if updated == 0 {
		return Source{}, ErrNotFound
	}
	return FindSource(ctx, userID, id)
}

func DeleteSource(ctx context.Context, userID int64, id string) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		now := date.Now(ctx)
		updated, err := liveSource(userID, id).Update(ctx, db.Values{
			"status": SourceStopped, "source_key": "deleted:" + id, "unsubscribe_url": nil,
			"deleted_at": now, "updated_at": now,
		})
		if err != nil {
			return err
		}
		if updated == 0 {
			return ErrNotFound
		}
		if err := deleteUnsavedMessages(ctx, userID, id); err != nil {
			return err
		}
		return deleteEmptyDeletedSources(ctx, userID)
	})
}

func Unsubscribe(ctx context.Context, userID int64, id string, client *httpclient.Client) error {
	target, err := owned("newsletter_sources", userID).WhereEq("id", id).WhereNull("deleted_at").Value[*string](ctx, "unsubscribe_url")
	if db.IsNotFound(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if target == nil {
		return ErrUnsubscribeUnsupported
	}
	if err := postOneClickUnsubscribe(ctx, client, *target); err != nil {
		return ErrUnsubscribeRefused
	}
	return DeleteSource(ctx, userID, id)
}

func createManualSource(ctx context.Context, userID int64, title string) (string, error) {
	id := str.ULID()
	now := date.Now(ctx)
	_, err := insertOwned(ctx, "newsletter_sources", userID, db.Values{
		"id": id, "source_key": "manual:" + id, "identity_kind": "manual", "title": title,
		"status": SourceActive, "created_at": now, "updated_at": now,
	})
	return id, err
}

func liveSource(userID int64, id string) *db.Query {
	return owned("newsletter_sources", userID).WhereEq("id", id).WhereNull("deleted_at")
}

func sourcesWithStats(ctx context.Context, userID int64) *db.Query {
	now := date.Now(ctx)
	issues := func() *db.Query {
		return sameOwner("newsletter_messages as m", "s").WhereColumn("m.source_id", "=", "s.id")
	}
	recent := func(days int) *db.Query {
		return issues().WhereGe("m.received_at", now.AddDate(0, 0, -days)).WhereLt("m.received_at", now).SelectRaw("count(*)")
	}
	saved := joinSameOwner(sameOwner("newsletter_saves as sv", "s"), "newsletter_messages as m", "sv", func(j *db.Query) *db.Query {
		return j.WhereColumn("m.id", "=", "sv.message_id")
	}).WhereColumn("m.source_id", "=", "s.id").SelectRaw("count(*)")
	return owned("newsletter_sources as s", userID).WhereNull("s.deleted_at").
		Select("s.id", "s.title", "s.sender_name", "s.sender_address", "s.status", "s.is_primary", "s.tags",
			"s.unsubscribe_url", "s.first_received_at", "s.last_received_at").
		SelectSub(issues().OrderByDesc("m.received_at").OrderByDesc("m.id").Limit(1).Select("m.slug"), "latest_entry_slug").
		SelectSub(issues().SelectRaw("count(*)"), "issue_count").
		SelectSub(saved, "saved_count").
		SelectSub(recent(7), "count_7d").
		SelectSub(recent(28), "count_28d").
		SelectSub(recent(56), "count_56d").
		SelectSub(recent(84), "count_84d")
}

func (row sourceRow) source(now time.Time) Source {
	tags := row.Tags.V
	if tags == nil {
		tags = []string{}
	}
	latest := ""
	if row.LatestEntrySlug != nil {
		latest = *row.LatestEntrySlug
	}
	return Source{
		ID: row.ID, Kind: "newsletter", Title: row.Title, SenderName: row.SenderName, SenderAddress: row.SenderAddress,
		Primary: row.IsPrimary, CanUnsubscribe: row.UnsubscribeURL != nil, LatestEntrySlug: latest, Tags: tags,
		Status: row.Status, LastReceivedAt: row.LastReceivedAt,
		Frequency:  frequency(row.FirstReceivedAt, row.Count7d, row.Count28d, row.Count56d, row.Count84d, now),
		IssueCount: row.IssueCount, SavedByYou: row.SavedCount,
	}
}

func frequency(first *time.Time, c7, c28, c56, c84 int64, now time.Time) string {
	if first == nil {
		return "noPosts"
	}
	switch {
	case c7 >= 5:
		return "daily"
	case c28 >= 3:
		return "weekly"
	case c56 >= 3:
		return "biweekly"
	case c84 >= 2:
		return "monthly"
	case now.Sub(*first) <= 30*24*time.Hour:
		return "new"
	}
	return "irregular"
}

func deleteUnsavedMessages(ctx context.Context, userID int64, sourceID string) error {
	_, err := owned("newsletter_messages as m", userID).WhereEq("m.source_id", sourceID).
		WhereNotExists(sameOwner("newsletter_saves as sv", "m").WhereColumn("sv.message_id", "=", "m.id")).
		Delete(ctx)
	return err
}

func deleteEmptyDeletedSources(ctx context.Context, userID int64) error {
	_, err := owned("newsletter_sources as s", userID).WhereNotNull("s.deleted_at").
		WhereNotExists(sameOwner("newsletter_messages as m", "s").WhereColumn("m.source_id", "=", "s.id")).
		Delete(ctx)
	return err
}

func cleanTags(tags []string) ([]string, error) {
	seen := make(map[string]struct{}, len(tags))
	cleaned := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" || utf8.RuneCountInString(tag) > MaxTagLength {
			return nil, ErrInvalid
		}
		key := strings.ToLower(tag)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		cleaned = append(cleaned, tag)
	}
	return cleaned, nil
}

func postOneClickUnsubscribe(ctx context.Context, client *httpclient.Client, target string) error {
	ctx, cancel := context.WithTimeout(ctx, unsubscribeTimeout)
	defer cancel()
	resp, err := client.
		CheckRedirect(func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }).
		Form(url.Values{"List-Unsubscribe": {"One-Click"}}).
		Stream(ctx, http.MethodPost, target)
	if err != nil {
		err = withoutPersonalizedURL(err)
		slog.WarnContext(ctx, "newsletter unsubscribe request failed", "err", err)
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		slog.WarnContext(ctx, "newsletter unsubscribe refused", "status", resp.StatusCode)
		return ErrUnsubscribeRefused
	}
	return nil
}

func withoutPersonalizedURL(err error) error {
	if failed, ok := errors.AsType[*httpclient.ConnectionError](err); ok {
		return failed.Err
	}
	return err
}
