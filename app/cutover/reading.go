package cutover

import (
	"context"

	"go.laravel.com/db"
)

const goneEntry = "its entry is gone from the archive, so there is nothing to mark read"

func ImportReading(ctx context.Context, source *db.DB, readers Readers) ([]Imported, error) {
	feeds, feedReport, err := importFeeds(ctx, source)
	if err != nil {
		return nil, err
	}
	entries, entryReport, err := importEntries(ctx, source, feeds)
	if err != nil {
		return nil, err
	}
	subscriptionReport, err := importSubscriptions(ctx, source, readers, feeds)
	if err != nil {
		return nil, err
	}
	saveReport, err := importSaves(ctx, source, readers)
	if err != nil {
		return nil, err
	}
	openReport, err := importFeedOpens(ctx, source, readers, entries)
	if err != nil {
		return nil, err
	}
	return []Imported{feedReport, entryReport, subscriptionReport, saveReport, openReport}, nil
}

type oldFeed struct {
	FeedURL             string `db:"feed_url"`
	Kind                string
	SiteURL             *string `db:"site_url"`
	Title               *string
	Etag                *string
	LastModified        *string
	LastFetchedAt       *string
	IconURL             *string `db:"icon_url"`
	IconFetchedAt       *string
	CreatedAt           string
	UpdatedAt           string
	ConsecutiveFailures int64
	NextFetchAt         *string
	OrphanedAt          *string
	LoneFailures        int64
	ChannelGoneAt       *string
}

func importFeeds(ctx context.Context, source *db.DB) (map[string]int64, Imported, error) {
	report := Imported{Table: "feeds"}
	old, err := db.Select[oldFeed](source.Context(ctx), "select * from feeds order by created_at, feed_url")
	if err != nil {
		return nil, report, err
	}
	report.Read = len(old)
	rows := make([]db.Values, 0, len(old))
	for _, f := range old {
		var c converter
		row := db.Values{
			"feed_url": f.FeedURL, "kind": f.Kind, "site_url": f.SiteURL, "title": f.Title,
			"etag": f.Etag, "last_modified": f.LastModified,
			"last_fetched_at":      c.maybeAt("last_fetched_at", f.LastFetchedAt),
			"icon_url":             f.IconURL,
			"icon_fetched_at":      c.maybeAt("icon_fetched_at", f.IconFetchedAt),
			"consecutive_failures": f.ConsecutiveFailures, "lone_failures": f.LoneFailures,
			"next_fetch_at":   c.maybeAt("next_fetch_at", f.NextFetchAt),
			"orphaned_at":     c.maybeAt("orphaned_at", f.OrphanedAt),
			"channel_gone_at": c.maybeAt("channel_gone_at", f.ChannelGoneAt),
			"created_at":      c.at("created_at", f.CreatedAt),
			"updated_at":      c.at("updated_at", f.UpdatedAt),
		}
		if err := c.row("feeds", f.FeedURL); err != nil {
			return nil, report, err
		}
		rows = append(rows, row)
	}
	if err := insert(ctx, "feeds", rows); err != nil {
		return nil, report, err
	}
	report.Written = len(rows)
	type feedID struct {
		ID      int64
		FeedURL string `db:"feed_url"`
	}
	ids, err := db.Table("feeds").Select("id", "feed_url").Get[feedID](ctx)
	if err != nil {
		return nil, report, err
	}
	byURL := make(map[string]int64, len(ids))
	for _, f := range ids {
		byURL[f.FeedURL] = f.ID
	}
	return byURL, report, nil
}

type oldEntry struct {
	ID            int64
	FeedURL       string `db:"feed_url"`
	GUID          string `db:"guid"`
	EntrySlug     string
	URL           string `db:"url"`
	Title         *string
	ContentHTML   *string `db:"content_html"`
	ContentType   string
	PublishedAt   string
	FetchedAt     string
	Metadata      *string
	ExtractedBody *string
	RecordCID     *string `db:"record_cid"`
}

func importEntries(ctx context.Context, source *db.DB, feeds map[string]int64) (map[string]int64, Imported, error) {
	report := Imported{Table: "feed_entries"}
	slugs := map[string]int64{}
	var batch []db.Values
	for entry, err := range db.Cursor[oldEntry](source.Context(ctx), "select * from feed_entries order by id") {
		if err != nil {
			return nil, report, err
		}
		report.Read++
		var c converter
		published := entry.PublishedAt
		row := db.Values{
			"id": entry.ID, "feed_id": feeds[entry.FeedURL], "guid": entry.GUID, "slug": entry.EntrySlug, "url": entry.URL,
			"title": entry.Title, "content_html": entry.ContentHTML, "content_type": entry.ContentType,
			"published_at":   c.maybeAt("published_at", &published),
			"fetched_at":     c.at("fetched_at", entry.FetchedAt),
			"metadata":       c.maybeDocument("metadata", entry.Metadata),
			"extracted_body": entry.ExtractedBody, "record_cid": entry.RecordCID,
		}
		if err := c.row("feed_entries", entry.EntrySlug); err != nil {
			return nil, report, err
		}
		slugs[entry.EntrySlug] = entry.ID
		if batch = append(batch, row); len(batch) == 200 {
			if err := insert(ctx, "feed_entries", batch); err != nil {
				return nil, report, err
			}
			batch = nil
		}
	}
	if err := insert(ctx, "feed_entries", batch); err != nil {
		return nil, report, err
	}
	report.Written = len(slugs)
	return slugs, report, nil
}

type oldSubscription struct {
	DID         string `db:"did"`
	Rkey        string
	AtURI       string `db:"at_uri"`
	FeedURL     string `db:"feed_url"`
	Kind        string
	SidecarRkey *string
	Title       *string
	IsPrimary   int64
	Tags        *string
	CreatedAt   string
	UpdatedAt   string
}

func importSubscriptions(ctx context.Context, source *db.DB, readers Readers, feeds map[string]int64) (Imported, error) {
	report := Imported{Table: "user_subscriptions → subscriptions"}
	old, err := db.Select[oldSubscription](source.Context(ctx), "select * from user_subscriptions order by did, rkey")
	if err != nil {
		return report, err
	}
	report.Read = len(old)
	rows := make([]db.Values, 0, len(old))
	for _, s := range old {
		var c converter
		userID, err := readers.id(s.DID)
		if err != nil {
			return report, err
		}
		row := db.Values{
			"user_id": userID, "feed_id": feeds[s.FeedURL], "rkey": s.Rkey, "at_uri": s.AtURI, "kind": s.Kind,
			"sidecar_rkey": s.SidecarRkey, "title": s.Title, "is_primary": s.IsPrimary == 1,
			"tags":       c.tags("tags", s.Tags),
			"created_at": c.at("created_at", s.CreatedAt),
			"updated_at": c.at("updated_at", s.UpdatedAt),
		}
		if err := c.row("user_subscriptions", s.AtURI); err != nil {
			return report, err
		}
		rows = append(rows, row)
	}
	for chunk := range chunks(rows) {
		if err := db.Table("subscriptions").Insert(ctx, chunk...); err != nil {
			return report, err
		}
	}
	report.Written = len(rows)
	return report, nil
}

type oldSave struct {
	DID       string `db:"did"`
	Rkey      string
	AtURI     string  `db:"at_uri"`
	ItemURL   string  `db:"item_url"`
	FeedURL   *string `db:"feed_url"`
	Tags      *string
	CreatedAt string
	UpdatedAt string
}

func importSaves(ctx context.Context, source *db.DB, readers Readers) (Imported, error) {
	report := Imported{Table: "user_saves → saves"}
	old, err := db.Select[oldSave](source.Context(ctx), "select * from user_saves order by did, rkey")
	if err != nil {
		return report, err
	}
	report.Read = len(old)
	rows := make([]db.Values, 0, len(old))
	for _, s := range old {
		var c converter
		userID, err := readers.id(s.DID)
		if err != nil {
			return report, err
		}
		row := db.Values{
			"user_id": userID, "rkey": s.Rkey, "at_uri": s.AtURI, "item_url": s.ItemURL, "feed_url": s.FeedURL,
			"tags":       c.tags("tags", s.Tags),
			"created_at": c.at("created_at", s.CreatedAt),
			"updated_at": c.at("updated_at", s.UpdatedAt),
		}
		if err := c.row("user_saves", s.AtURI); err != nil {
			return report, err
		}
		rows = append(rows, row)
	}
	for chunk := range chunks(rows) {
		if err := db.Table("saves").Insert(ctx, chunk...); err != nil {
			return report, err
		}
	}
	report.Written = len(rows)
	return report, nil
}

func importFeedOpens(ctx context.Context, source *db.DB, readers Readers, entries map[string]int64) (Imported, error) {
	report := Imported{Table: "entry_opens (feed)"}
	type open struct {
		DID       string `db:"did"`
		EntrySlug string
		OpenedAt  string
	}
	old, err := db.Select[open](source.Context(ctx), "select did, entry_slug, opened_at from entry_opens where kind = 'feed' order by did, entry_slug")
	if err != nil {
		return report, err
	}
	report.Read = len(old)
	var rows []db.Values
	for _, o := range old {
		entryID, ok := entries[o.EntrySlug]
		if !ok {
			report.skip(goneEntry)
			continue
		}
		userID, err := readers.id(o.DID)
		if err != nil {
			return report, err
		}
		var c converter
		row := db.Values{"user_id": userID, "feed_entry_id": entryID, "opened_at": c.at("opened_at", o.OpenedAt)}
		if err := c.row("entry_opens", o.DID+" "+o.EntrySlug); err != nil {
			return report, err
		}
		rows = append(rows, row)
	}
	if err := insert(ctx, "entry_opens", rows); err != nil {
		return report, err
	}
	report.Written = len(rows)
	return report, nil
}
