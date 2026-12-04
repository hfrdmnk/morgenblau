package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createEntryOpensTable(ctx context.Context) error {
	return schema.Create(ctx, "entry_opens", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.ForeignID("feed_entry_id").Nullable().Constrained().CascadeOnDelete()
		table.ULID("newsletter_message_id").Nullable()
		table.Timestamp("opened_at")

		table.Unique("user_id", "feed_entry_id")
		table.Unique("user_id", "newsletter_message_id")
		table.Check("entry_opens_one_entry", "num_nonnulls(feed_entry_id, newsletter_message_id) = 1")
		table.Foreign("user_id", "newsletter_message_id").References("newsletter_messages", "user_id", "id").CascadeOnDelete()
	})
}
