package commands

import (
	"context"
	"log/slog"

	"go.laravel.com/schedule"

	"app/oauth/store"
)

func Schedule(ctx context.Context, s *schedule.Schedule) {
	s.Command("inspire").Hourly()
	s.Call("oauth-auth-request-gc", DeleteExpiredAuthRequests).EveryFiveMinutes()
}

func DeleteExpiredAuthRequests(ctx context.Context) error {
	deleted, err := store.Store{}.DeleteExpiredAuthRequests(ctx)
	if err != nil {
		return err
	}
	if deleted > 0 {
		slog.DebugContext(ctx, "auth request GC", "deleted", deleted)
	}
	return nil
}
