package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createNewsletterTables(ctx context.Context) error {
	err := schema.Create(ctx, "newsletter_addresses", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Unique().Constrained().CascadeOnDelete()
		table.String("local_part").Unique()
		table.Timestamps()

		table.Unique("user_id", "local_part")
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "newsletter_sources", func(table *schema.Blueprint) {
		table.ULID("id").Primary()
		table.ForeignID("user_id")
		table.Text("source_key")
		table.Enum("identity_kind", "list_id", "from", "manual")
		table.Text("identity_value").Nullable()
		table.Text("title")
		table.Text("sender_name").Nullable()
		table.Text("sender_address").Default("")
		table.Enum("status", "active", "stopped").Default("active")
		table.Timestamp("accept_after").Nullable()
		table.Boolean("is_primary").Default(false)
		table.JSONB("tags").Default("[]")
		table.Text("unsubscribe_url").Nullable()
		table.Timestamp("first_received_at").Nullable()
		table.Timestamp("last_received_at").Nullable()
		table.Timestamps()
		table.SoftDeletes()

		table.Unique("user_id", "source_key")
		table.Unique("user_id", "id")
		table.Index("user_id", "status", "title")
		table.Foreign("user_id").References("newsletter_addresses", "user_id").RestrictOnDelete()
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "newsletter_receipts", func(table *schema.Blueprint) {
		table.ULID("id").Primary()
		table.ForeignID("user_id")
		table.Text("envelope_from")
		table.Text("recipient")
		table.String("recipient_local_part")
		table.Timestamp("received_at")
		table.Binary("raw_mime")
		table.BigInteger("reserved_bytes")
		table.Integer("attempts").Default(0)
		table.Text("last_error").Nullable()
		table.Timestamp("next_attempt_at").Nullable()
		table.Timestamp("created_at")

		table.Index("next_attempt_at", "created_at")
		table.Check("newsletter_receipts_reserved_bytes_check", "reserved_bytes >= 0")
		table.Foreign("user_id", "recipient_local_part").References("newsletter_addresses", "user_id", "local_part").RestrictOnDelete()
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "newsletter_messages", func(table *schema.Blueprint) {
		table.ULID("id").Primary()
		table.ForeignID("user_id")
		table.ULID("source_id")
		table.String("slug").Unique()
		table.Text("dedupe_key")
		table.Text("message_id").Nullable()
		table.Text("title").Nullable()
		table.Text("sender_name").Nullable()
		table.Text("sender_address").Default("")
		table.Timestamp("sent_at").Nullable()
		table.Timestamp("received_at")
		table.Text("body_html_blocked").Nullable()
		table.Text("body_html_remote").Nullable()
		table.Text("body_text").Nullable()
		table.Boolean("has_blocked_remote_images").Default(false)
		table.Boolean("remote_images_allowed").Default(false)
		table.JSONB("attachment_summary").Nullable()
		table.BigInteger("storage_bytes").Default(0)
		table.Timestamps()

		table.Unique("user_id", "id")
		table.Unique("user_id", "dedupe_key")
		table.Index("user_id", "received_at")
		table.Index("source_id", "received_at")
		table.Check("newsletter_messages_storage_bytes_check", "storage_bytes >= 0")
		table.Foreign("user_id", "source_id").References("newsletter_sources", "user_id", "id").RestrictOnDelete()
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "newsletter_inline_assets", func(table *schema.Blueprint) {
		table.ULID("token").Primary()
		table.ForeignID("user_id")
		table.ULID("message_id")
		table.Text("content_id")
		table.String("media_type")
		table.Binary("data")
		table.String("content_hash")
		table.Timestamp("created_at")

		table.Unique("message_id", "content_id")
		table.Foreign("user_id", "message_id").References("newsletter_messages", "user_id", "id").CascadeOnDelete()
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "newsletter_saves", func(table *schema.Blueprint) {
		table.ULID("id").Primary()
		table.ForeignID("user_id")
		table.ULID("message_id")
		table.JSONB("tags").Default("[]")
		table.Timestamp("created_at")

		table.Unique("user_id", "message_id")
		table.Index("user_id", "created_at")
		table.Foreign("user_id", "message_id").References("newsletter_messages", "user_id", "id").CascadeOnDelete()
	})
}
