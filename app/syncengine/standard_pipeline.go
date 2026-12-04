package syncengine

import (
	"context"
	"html"
	"log/slog"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/standardfeed"
)

func (p Pipeline) fetchStandardfeed(ctx context.Context, pubURI string) error {
	pub, err := p.Standard.GetPublication(ctx, pubURI)
	if err != nil {
		return err
	}
	docs, err := p.Standard.ListDocuments(ctx, pubURI)
	if err != nil {
		return err
	}

	now := date.Now(ctx)
	return db.Transaction(ctx, func(ctx context.Context) error {
		feedID, err := upsertFeed(ctx, catalogFeed{URL: pubURI, Kind: kindStandardfeed, SiteURL: nilIfEmpty(pub.URL), Title: nilIfEmpty(pub.Name)}, now)
		if err != nil {
			return err
		}
		if pub.IconURL != "" {
			bestEffort(ctx, "icon persist", pubURI, func(ctx context.Context) error {
				_, err := db.Table("feeds").WhereEq("id", feedID).Update(ctx, db.Values{"icon_url": pub.IconURL, "icon_fetched_at": now, "updated_at": now})
				return err
			})
		}
		bestEffort(ctx, "fetch state update", pubURI, func(ctx context.Context) error {
			_, err := db.Table("feeds").WhereEq("id", feedID).Update(ctx, db.Values{
				"etag":                 nil,
				"last_modified":        nil,
				"last_fetched_at":      now,
				"updated_at":           now,
				"consecutive_failures": 0,
				"next_fetch_at":        nil,
				"lone_failures":        0,
				"channel_gone_at":      nil,
			})
			return err
		})

		type cachedEntry struct {
			GUID      string  `db:"guid"`
			RecordCID *string `db:"record_cid"`
		}
		local, err := db.Table("feed_entries").Select("guid", "record_cid").WhereEq("feed_id", feedID).Get[cachedEntry](ctx)
		if err != nil {
			return err
		}
		localCID := make(map[string]*string, len(local))
		for _, row := range local {
			localCID[row.GUID] = row.RecordCID
		}

		remote := make(map[string]bool, len(docs))
		for _, doc := range docs {
			remote[doc.URI] = true
			if doc.Title == "" || doc.PublishedAt == "" {
				slog.WarnContext(ctx, "standardpipeline: skipping malformed document", "uri", doc.URI)
				continue
			}
			if cid, known := localCID[doc.URI]; known && cid != nil && *cid == doc.CID {
				continue
			}
			bestEffort(ctx, "entry upsert", pubURI, func(ctx context.Context) error {
				return upsertDocument(ctx, feedID, pub, doc, pubURI, now)
			})
		}

		for guid := range localCID {
			if remote[guid] {
				continue
			}
			bestEffort(ctx, "entry delete", pubURI, func(ctx context.Context) error {
				_, err := db.Table("feed_entries").WhereEq("feed_id", feedID).WhereEq("guid", guid).Delete(ctx)
				return err
			})
		}
		return nil
	})
}

func upsertDocument(ctx context.Context, feedID int64, pub *standardfeed.Publication, doc standardfeed.Document, pubURI string, now time.Time) error {
	summary := doc.Description
	if summary == "" {
		summary = doc.TextContent
	}
	var extracted *string
	if doc.Path == "" && doc.TextContent != "" {
		extracted = nilIfEmpty(plaintextToHTML(doc.TextContent))
	}
	var metadata any
	if doc.CoverImageURL != "" {
		metadata = db.NewJSON(map[string]any{"image": doc.CoverImageURL})
	}
	published := now
	if t, err := time.Parse(time.RFC3339, strings.TrimSpace(doc.PublishedAt)); err == nil {
		published = t.UTC()
	}
	_, err := db.Table("feed_entries").Upsert(ctx,
		[]db.Values{{
			"feed_id":        feedID,
			"guid":           doc.URI,
			"slug":           EntrySlug(pubURI, doc.URI),
			"url":            canonicalDocumentURL(pub.URL, doc.Path),
			"title":          nilIfEmpty(strings.TrimSpace(doc.Title)),
			"content_html":   nilIfEmpty(sanitizer.Sanitize(summary)),
			"content_type":   "blogpost",
			"published_at":   published,
			"fetched_at":     now,
			"metadata":       metadata,
			"extracted_body": extracted,
			"record_cid":     doc.CID,
		}},
		[]string{"feed_id", "guid"},
		[]string{"url", "title", "content_html", "content_type", "published_at", "fetched_at", "metadata", "extracted_body", "record_cid"},
	)
	return err
}

func canonicalDocumentURL(baseURL, path string) string {
	if path == "" || baseURL == "" {
		return ""
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return strings.TrimRight(baseURL, "/") + path
}

func plaintextToHTML(text string) string {
	var b strings.Builder
	for block := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n\n") {
		block = strings.TrimSpace(block)
		if block == "" {
			continue
		}
		b.WriteString("<p>")
		b.WriteString(strings.ReplaceAll(html.EscapeString(block), "\n", "<br>"))
		b.WriteString("</p>")
	}
	return b.String()
}
