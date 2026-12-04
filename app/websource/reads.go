package websource

import (
	"context"
	"time"

	"go.laravel.com/db"
)

type ReaderCount struct {
	UserID int64
	Count  int64
}

type ReaderSpend struct {
	UserID int64
	USD    float64
}

func (s *Service) GeneratedSubscriptionsByReader(ctx context.Context) ([]ReaderCount, error) {
	p := s.FeedURLPrefixes()
	return db.Table("subscriptions as s").
		Join("feeds as f", "f.id", "=", "s.feed_id").
		Select("s.user_id").
		SelectRaw("count(*) as count").
		WhereRaw("(starts_with(f.feed_url, ?) OR starts_with(f.feed_url, ?))", p.Current, p.Legacy).
		GroupBy("s.user_id").
		OrderBy("s.user_id").
		Get[ReaderCount](ctx)
}

func CreatedByReader(ctx context.Context) ([]ReaderCount, error) {
	return db.Table("web_sources").
		Select("created_by_user_id as user_id").
		SelectRaw("count(*) as count").
		GroupBy("created_by_user_id").
		OrderBy("created_by_user_id").
		Get[ReaderCount](ctx)
}

func SetupSpendByReader(ctx context.Context) ([]ReaderSpend, error) {
	return db.Table("web_sources").
		Select("created_by_user_id as user_id").
		SelectRaw("COALESCE(SUM((setup_cost->>'usd')::double precision), 0) as usd").
		GroupBy("created_by_user_id").
		OrderBy("created_by_user_id").
		Get[ReaderSpend](ctx)
}

func ModelSpendSince(ctx context.Context, since time.Time) (float64, error) {
	return db.Table("web_model_spend").WhereGe("spent_at", since).Sum[float64](ctx, "usd")
}
