package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addStorageToUsers(ctx context.Context) error {
	return schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.String("storage").Nullable()
	})
}
