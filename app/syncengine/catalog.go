package syncengine

import (
	"context"
	"time"

	"go.laravel.com/db"
)

const (
	kindRSS          = "rss"
	kindStandardfeed = "standardfeed"
)

type catalogFeed struct {
	URL     string
	Kind    string
	SiteURL *string
	Title   *string
}

func upsertFeed(ctx context.Context, feed catalogFeed, now time.Time) (int64, error) {
	if feed.Kind == "" {
		feed.Kind = kindRSS
	}
	_, err := db.Table("feeds").UpsertSet(ctx,
		[]db.Values{{
			"feed_url":   feed.URL,
			"kind":       feed.Kind,
			"site_url":   feed.SiteURL,
			"title":      feed.Title,
			"created_at": now,
			"updated_at": now,
		}},
		[]string{"feed_url"},
		db.Values{
			"site_url":    db.Raw("coalesce(nullif(?, ''), feeds.site_url)", db.Excluded("site_url")),
			"title":       db.Raw("coalesce(?, feeds.title)", db.Excluded("title")),
			"updated_at":  db.Excluded("updated_at"),
			"orphaned_at": nil,
		},
	)
	if err != nil {
		return 0, err
	}
	return db.Table("feeds").WhereEq("feed_url", feed.URL).Value[int64](ctx, "id")
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
