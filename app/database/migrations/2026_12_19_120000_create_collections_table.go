package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createCollectionsTable(ctx context.Context) error {
	err := schema.Create(ctx, "collections", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("rkey")
		table.Text("at_uri")
		table.String("cid")
		table.Text("name").Nullable()
		table.Text("description").Nullable()
		table.JSONB("items").Default("[]")
		table.Timestamp("hidden_at").Nullable()
		table.Timestamps()

		table.Unique("user_id", "rkey")
	})
	if err != nil {
		return err
	}
	return schema.Alter(ctx, "subscriptions", func(table *schema.Blueprint) {
		table.Text("via_uri").Nullable()
		table.String("via_cid").Nullable()
		table.Index("via_uri")
	})
}
