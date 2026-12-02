package syncengine

import (
	"context"
	"log/slog"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/task"

	"app/fetcher"
)

const FeedSweepGrace = 30 * 24 * time.Hour

func RefreshDueFeeds(ctx context.Context) error {
	urls, err := db.Table("feeds").
		WhereExists(db.Table("subscriptions").WhereColumn("subscriptions.feed_id", "=", "feeds.id")).
		WhereGroup(func(q *db.Query) *db.Query {
			return q.WhereNull("next_fetch_at").OrWhereLe("next_fetch_at", date.Now(ctx))
		}).
		OrderBy("feed_url").
		Pluck[string](ctx, "feed_url")
	if err != nil {
		return err
	}
	_ = task.Each(ctx, urls, fetcher.WorkerPoolSize, func(ctx context.Context, url string) error {
		if err := (Pipeline{}).Fetch(ctx, url); err != nil {
			slog.DebugContext(ctx, "global feed fetch: feed failed", "url", url, "err", err)
		}
		return nil
	})
	slog.InfoContext(ctx, "global feed fetch", "feeds", len(urls))
	return ctx.Err()
}

func SweepUnfollowedFeeds(ctx context.Context) error {
	now := date.Now(ctx)
	cutoff := now.Add(-FeedSweepGrace)
	followed := func() *db.Query {
		return db.Table("subscriptions").WhereColumn("subscriptions.feed_id", "=", "feeds.id")
	}
	var feeds, webSources int64
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := db.Table("feeds").WhereNotNull("orphaned_at").WhereExists(followed()).Update(ctx, db.Values{"orphaned_at": nil}); err != nil {
			return err
		}
		if _, err := db.Table("feeds").WhereNull("orphaned_at").WhereNotExists(followed()).Update(ctx, db.Values{"orphaned_at": now}); err != nil {
			return err
		}
		var err error
		feeds, err = db.Table("feeds").
			WhereLe("orphaned_at", cutoff).
			WhereNotExists(followed()).
			WhereNotExists(db.Table("feed_entries").
				Join("saves", "saves.item_url", "=", "feed_entries.url").
				WhereColumn("feed_entries.feed_id", "=", "feeds.id")).
			Delete(ctx)
		if err != nil {
			return err
		}
		webSources, err = db.Table("web_sources").
			WhereLe("offered_at", cutoff).
			WhereGroup(func(q *db.Query) *db.Query {
				return q.WhereNull("served_at").OrWhereLe("served_at", cutoff)
			}).
			WhereNotExists(db.Table("feeds").WhereRaw("feeds.feed_url like '%/feed/' || web_sources.id or feeds.feed_url like '%/web/' || web_sources.id")).
			Delete(ctx)
		return err
	})
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "feed sweep", "feeds", feeds, "web_sources", webSources)
	return nil
}
