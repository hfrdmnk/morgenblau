package commands

import (
	"context"
	"log/slog"

	"go.laravel.com/schedule"

	"app/oauth/store"
)

const WakeCron = "7 */2 * * *"

func Schedule(ctx context.Context, s *schedule.Schedule) {
	s.Call("oauth-auth-request-gc", DeleteExpiredAuthRequests).Cron(WakeCron).OnOneRunner()
	s.Call("web-source-polls", QueueWebSourcePolls).Cron(WakeCron).OnOneRunner()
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
