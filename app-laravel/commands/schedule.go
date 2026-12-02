package commands

import (
	"context"
	"log/slog"

	"go.laravel.com/schedule"

	"app/newsletters"
	"app/oauth/store"
)

const WakeCron = "7 */2 * * *"

func Schedule(ctx context.Context, s *schedule.Schedule) {
	s.Call("oauth-auth-request-gc", DeleteExpiredAuthRequests).Cron(WakeCron).OnOneRunner()
	s.Call("newsletter-receipt-sweep", SweepNewsletterReceipts).Cron(WakeCron).OnOneRunner()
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

func SweepNewsletterReceipts(ctx context.Context) error {
	dispatched, err := newsletters.SweepReceipts(ctx)
	if dispatched > 0 {
		slog.InfoContext(ctx, "newsletter receipt sweep", "dispatched", dispatched)
	}
	return err
}
