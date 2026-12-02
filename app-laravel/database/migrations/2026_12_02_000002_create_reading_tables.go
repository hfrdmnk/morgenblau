package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createReadingTables(ctx context.Context) error {
	err := schema.Create(ctx, "subscriptions", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.ForeignID("feed_id").Constrained().RestrictOnDelete()
		table.String("rkey")
		table.Text("at_uri")
		table.String("kind").Default("rss")
		table.String("sidecar_rkey").Nullable()
		table.Text("title").Nullable()
		table.Boolean("is_primary").Default(false)
		table.JSONB("tags").Default("[]")
		table.Timestamps()

		table.Unique("user_id", "rkey")
		table.Unique("user_id", "feed_id")
		table.Index("feed_id")
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "saves", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("rkey")
		table.Text("at_uri")
		table.Text("item_url")
		table.Text("feed_url").Nullable()
		table.JSONB("tags").Default("[]")
		table.Timestamps()

		table.Unique("user_id", "rkey")
		table.Unique("user_id", "item_url")
	})
}
