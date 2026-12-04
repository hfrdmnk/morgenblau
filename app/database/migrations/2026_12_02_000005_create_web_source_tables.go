package migrations

import (
	"context"

	"go.laravel.com/schema"
)

var webSourceHealth = []string{"ok", "needs_attention", "blocked_by_site", "broken"}

func createWebSourceTables(ctx context.Context) error {
	err := schema.Create(ctx, "web_sources", func(table *schema.Blueprint) {
		table.String("id").Primary()
		table.Text("listing_key").Unique()
		table.Text("listing_url")
		table.Text("site_url")
		table.Text("title").Default("")
		table.JSONB("recipe")
		table.Enum("health", webSourceHealth...)
		table.Text("health_reason").Default("")
		table.JSONB("setup_cost").Default("{}")
		table.ForeignID("created_by_user_id").References("users").RestrictOnDelete()
		table.Timestamp("setup_at")
		table.Enum("setup_health", webSourceHealth...)
		table.Text("setup_health_reason").Default("")
		table.BigInteger("setup_seq").Default(0)
		table.Timestamp("setup_tried_at")
		table.Timestamp("last_polled_at").Nullable()
		table.Timestamp("next_poll_at").Nullable().Index()
		table.Text("etag").Nullable()
		table.Text("last_modified").Nullable()
		table.String("link_set_hash").Nullable()
		table.Integer("consecutive_failures").Default(0)
		table.Timestamp("last_checked_at").Nullable()
		table.ForeignID("anchored_by_user_id").Nullable().References("users").NullOnDelete()
		table.Timestamp("anchored_at").Nullable()
		table.Timestamp("offered_at").Nullable()
		table.Timestamp("served_at").Nullable()
		table.Timestamps()

		table.Index("created_by_user_id", "created_at")
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "web_source_aliases", func(table *schema.Blueprint) {
		table.Text("listing_key").Primary()
		table.String("web_source_id").Index()

		table.Foreign("web_source_id").References("web_sources").CascadeOnDelete()
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "web_source_items", func(table *schema.Blueprint) {
		table.ID()
		table.String("web_source_id")
		table.Text("url")
		table.Text("title")
		table.Timestamp("published_at").Nullable()
		table.Text("excerpt").Default("")
		table.Timestamp("first_seen_at")
		table.Boolean("history").Default(false)
		table.Integer("position")

		table.Unique("web_source_id", "url")
		table.Foreign("web_source_id").References("web_sources").CascadeOnDelete()
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "web_source_polls", func(table *schema.Blueprint) {
		table.ID()
		table.String("web_source_id")
		table.Timestamp("polled_at")
		table.Integer("item_count")
		table.JSONB("urls")
		table.JSONB("titles")
		table.Text("url_template")
		table.Double("date_frac")
		table.Double("title_shape")

		table.Index("web_source_id", "id")
		table.Foreign("web_source_id").References("web_sources").CascadeOnDelete()
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "web_source_repairs", func(table *schema.Blueprint) {
		table.ID()
		table.String("web_source_id")
		table.Timestamp("attempted_at")
		table.Enum("cause", "detector", "weekly_check")
		table.Enum("outcome", "accepted", "false_alarm", "unresolved")
		table.Text("step").Default("")
		table.Text("rule").Default("")
		table.Text("reason").Default("")
		table.Boolean("used_model").Default(false)
		table.Double("usd").Default(0)

		table.Index("web_source_id", "attempted_at")
		table.Foreign("web_source_id").References("web_sources").CascadeOnDelete()
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "web_model_spend", func(table *schema.Blueprint) {
		table.ID()
		table.Timestamp("spent_at").Index()
		table.Enum("kind", "setup", "repair", "check", "anchor_check")
		table.Double("usd")
	})
}
