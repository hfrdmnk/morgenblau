package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createFeedTables(ctx context.Context) error {
	err := schema.Create(ctx, "feeds", func(table *schema.Blueprint) {
		table.ID()
		table.Text("feed_url").Unique()
		table.String("kind").Default("rss")
		table.Text("site_url").Nullable()
		table.Text("title").Nullable()
		table.Text("etag").Nullable()
		table.Text("last_modified").Nullable()
		table.Timestamp("last_fetched_at").Nullable()
		table.Text("icon_url").Nullable()
		table.Timestamp("icon_fetched_at").Nullable()
		table.Integer("consecutive_failures").Default(0)
		table.Integer("lone_failures").Default(0)
		table.Timestamp("next_fetch_at").Nullable().Index()
		table.Timestamp("orphaned_at").Nullable()
		table.Timestamp("channel_gone_at").Nullable()
		table.Timestamps()
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "feed_entries", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("feed_id").Constrained().CascadeOnDelete()
		table.Text("guid")
		table.String("slug").Unique()
		table.Text("url").Index()
		table.Text("title").Nullable()
		table.Text("content_html").Nullable()
		table.String("content_type")
		table.Timestamp("published_at").Nullable().Index()
		table.Timestamp("fetched_at")
		table.JSONB("metadata").Nullable()
		table.Text("extracted_body").Nullable()
		table.String("record_cid").Nullable()

		table.Unique("feed_id", "guid")
		table.Index("feed_id", "published_at")
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "video_transcripts", func(table *schema.Blueprint) {
		table.ForeignID("feed_entry_id").Primary().Constrained().CascadeOnDelete()
		table.String("video_id")
		table.Enum("status", "ready", "none")
		table.Text("transcript").Nullable()
		table.Timestamp("checked_at")

		table.Check("video_transcripts_ready_has_transcript", "(status = 'ready') = (transcript is not null)")
	})
}
