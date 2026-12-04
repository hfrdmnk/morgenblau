package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

func coalesceReaderSyncs(ctx context.Context) error {
	err := schema.Alter(ctx, "sync_runs", func(table *schema.Blueprint) {
		table.Boolean("rerun").Default(false)
	})
	if err != nil {
		return err
	}

	_, err = db.Exec(ctx, "create unique index sync_runs_one_active_sync_per_user on sync_runs (user_id) where kind = 'sync_user' and status in ('pending', 'running')")
	return err
}
