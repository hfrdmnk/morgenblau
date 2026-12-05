package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addHttpsCheckToFeeds(ctx context.Context) error {
	return schema.Alter(ctx, "feeds", func(table *schema.Blueprint) {
		table.Timestamp("https_checked_at").Nullable()
		table.Boolean("serves_https").Default(false)
	})
}
