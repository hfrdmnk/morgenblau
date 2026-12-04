package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createSyncRunsTable(ctx context.Context) error {
	return schema.Create(ctx, "sync_runs", func(table *schema.Blueprint) {
		table.ULID("id").Primary()
		table.ForeignID("user_id").Nullable().Constrained().CascadeOnDelete()
		table.ForeignID("feed_id").Nullable().Constrained().CascadeOnDelete()
		table.Enum("kind", "sync_user", "fetch_feed")
		table.String("trigger").Nullable()
		table.Enum("status", "pending", "running", "done", "failed").Default("pending")
		table.Timestamp("started_at")
		table.Timestamp("finished_at").Nullable()
		table.Timestamps()

		table.Index("user_id", "status")
	})
}
