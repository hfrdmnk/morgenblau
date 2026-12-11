package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

func addPrivateMoves(ctx context.Context) error {
	err := schema.Alter(ctx, "sync_runs", func(table *schema.Blueprint) {
		table.Integer("moved").Default(0)
		table.Integer("total").Default(0)
	})
	if err != nil {
		return err
	}
	for _, statement := range []string{
		"alter table sync_runs drop constraint sync_runs_kind_check",
		"alter table sync_runs add constraint sync_runs_kind_check check (kind in ('sync_user', 'fetch_feed', 'move_to_private'))",
		"create unique index sync_runs_one_active_move_per_user on sync_runs (user_id) where kind = 'move_to_private' and status in ('pending', 'running')",
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}
	return schema.Create(ctx, "moved_records", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("collection")
		table.String("rkey")
		table.Timestamps()

		table.Unique("user_id", "collection", "rkey")
	})
}
