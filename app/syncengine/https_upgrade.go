package syncengine

import (
	"context"
	"fmt"
	"maps"
	"strings"

	"github.com/bluesky-social/indigo/atproto/syntax"
	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/task"

	"app/atprepo"
	"app/atsession"
	"app/lexicon"
	"app/models"
)

const maxApplyWrites = 200

type httpsMove struct {
	from, to string
}

func (e Engine) upgradeToHTTPS(ctx context.Context, user models.User, sess *atsession.Session) ([]string, error) {
	upgradable, err := db.Table("feeds").
		WhereIn("id", db.Table("subscriptions").Select("feed_id").WhereEq("user_id", user.ID)).
		WhereEq("serves_https", true).
		WhereLike("feed_url", "http://%", true).
		Pluck[string](ctx, "feed_url")
	if err != nil || len(upgradable) == 0 {
		return nil, err
	}

	head, err := e.repo().GetLatestCommit(ctx, sess, lexicon.Subscription)
	if err != nil {
		return nil, fmt.Errorf("read repository head: %w", err)
	}
	var subs, saves []atprepo.ListedRecord
	err = task.Run(ctx,
		func(ctx context.Context) (err error) {
			subs, err = e.repo().ListRecords(ctx, sess, lexicon.Subscription)
			return err
		},
		func(ctx context.Context) (err error) {
			saves, err = e.repo().ListRecords(ctx, sess, lexicon.Save)
			return err
		},
	)
	if err != nil {
		return nil, fmt.Errorf("list records to upgrade: %w", err)
	}

	followed := make(map[string]struct{}, len(subs))
	for _, r := range subs {
		followed[rssFeedURL(r.Value)] = struct{}{}
	}
	var (
		writes []atprepo.RecordWrite
		moves  []httpsMove
	)
	for _, from := range upgradable {
		move := httpsMove{from: from, to: "https://" + strings.TrimPrefix(from, "http://")}
		_, twin := followed[move.to]
		feedWrites := move.subscriptionWrites(subs, twin)
		if len(feedWrites) == 0 {
			continue
		}
		feedWrites = append(feedWrites, move.saveWrites(saves)...)
		if len(writes)+len(feedWrites) > maxApplyWrites {
			break
		}
		writes = append(writes, feedWrites...)
		moves = append(moves, move)
	}
	if len(writes) == 0 {
		return nil, nil
	}
	if _, err := e.repo().ApplyWritesIfCommit(ctx, sess, writes, head); err != nil {
		return nil, fmt.Errorf("rewrite records to https: %w", err)
	}

	moved := make([]string, 0, len(moves))
	for _, move := range moves {
		if err := copyReadingState(ctx, user.ID, move); err != nil {
			laravel.Report(ctx, fmt.Errorf("copy reading state from %s to %s: %w", move.from, move.to, err))
		}
		moved = append(moved, move.to)
	}
	return moved, nil
}

func (m httpsMove) subscriptionWrites(subs []atprepo.ListedRecord, twin bool) []atprepo.RecordWrite {
	var writes []atprepo.RecordWrite
	for _, r := range subs {
		if rssFeedURL(r.Value) != m.from {
			continue
		}
		write := atprepo.RecordWrite{Collection: syntax.NSID(lexicon.Subscription), Rkey: syntax.RecordKey(atprepo.RkeyFromATURI(r.URI))}
		if twin {
			write.Delete = true
		} else {
			source := maps.Clone(r.Value["source"].(map[string]any))
			source["feedUrl"] = m.to
			write.Record, write.Update = maps.Clone(r.Value), true
			write.Record["source"] = source
		}
		writes = append(writes, write)
	}
	return writes
}

func (m httpsMove) saveWrites(saves []atprepo.ListedRecord) []atprepo.RecordWrite {
	var writes []atprepo.RecordWrite
	for _, r := range saves {
		if feedURL, _ := r.Value["feedUrl"].(string); feedURL != m.from {
			continue
		}
		record := maps.Clone(r.Value)
		record["feedUrl"] = m.to
		writes = append(writes, atprepo.RecordWrite{Collection: syntax.NSID(lexicon.Save), Rkey: syntax.RecordKey(atprepo.RkeyFromATURI(r.URI)), Record: record, Update: true})
	}
	return writes
}

func rssFeedURL(record map[string]any) string {
	source, _ := record["source"].(map[string]any)
	if source["$type"] != lexicon.SourceRSS {
		return ""
	}
	feedURL, _ := source["feedUrl"].(string)
	return feedURL
}

func copyReadingState(ctx context.Context, userID int64, m httpsMove) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		from, err := model.Query[models.Feed]().WhereEq("feed_url", m.from).First(ctx)
		if err != nil {
			return err
		}
		toID, err := upsertFeed(ctx, catalogFeed{URL: m.to, SiteURL: from.SiteURL}, date.Now(ctx))
		if err != nil {
			return err
		}
		entries, err := model.Query[models.FeedEntry]().
			WhereEq("feed_id", from.ID).
			WhereNotIn("guid", db.Table("feed_entries").Select("guid").WhereEq("feed_id", toID)).
			Get(ctx)
		if err != nil {
			return err
		}
		if len(entries) > 0 {
			rows := make([]db.Values, 0, len(entries))
			for _, e := range entries {
				rows = append(rows, db.Values{
					"feed_id":        toID,
					"guid":           e.GUID,
					"slug":           EntrySlug(m.to, e.GUID),
					"url":            e.URL,
					"title":          e.Title,
					"content_html":   e.ContentHTML,
					"content_type":   e.ContentType,
					"published_at":   e.PublishedAt,
					"fetched_at":     e.FetchedAt,
					"metadata":       e.Metadata,
					"extracted_body": e.ExtractedBody,
				})
			}
			if _, err := db.Table("feed_entries").InsertOrIgnore(ctx, rows...); err != nil {
				return err
			}
		}
		_, err = db.Table("entry_opens").InsertUsing(ctx, []string{"user_id", "feed_entry_id", "opened_at"},
			db.Table("entry_opens as o").
				Join("feed_entries as old", "old.id", "=", "o.feed_entry_id").
				Join("feed_entries as new", "new.guid", "=", "old.guid").
				Select("o.user_id", "new.id", "o.opened_at").
				WhereEq("o.user_id", userID).
				WhereEq("old.feed_id", from.ID).
				WhereEq("new.feed_id", toID).
				WhereNotExists(db.Table("entry_opens as e").Select("e.id").WhereColumn("e.user_id", "=", "o.user_id").WhereColumn("e.feed_entry_id", "=", "new.id")),
		)
		return err
	})
}
