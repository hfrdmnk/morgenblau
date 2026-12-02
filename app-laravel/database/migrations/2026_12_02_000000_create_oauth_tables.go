package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createOAuthTables(ctx context.Context) error {
	err := schema.Create(ctx, "oauth_sessions", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("session_id")
		table.Binary("data")
		table.Timestamps()

		table.Unique("user_id", "session_id")
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "oauth_auth_requests", func(table *schema.Blueprint) {
		table.String("state").Primary()
		table.Binary("data")
		table.Timestamp("expires_at").Index()
		table.Timestamp("created_at")
	})
}
