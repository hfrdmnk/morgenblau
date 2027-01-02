package actions

import (
	"context"
	"encoding/json/v2"
	"net/url"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/services"
)

const dateLayout = "2006-01-02"

type Entry struct {
	ID          int64             `json:"id"`
	EntrySlug   string            `json:"entrySlug"`
	Title       *string           `json:"title"`
	URL         string            `json:"url"`
	ContentType string            `json:"contentType"`
	PublishedAt string            `json:"publishedAt"`
	Source      EntrySource       `json:"source"`
	Body        *string           `json:"body"`
	Metadata    *string           `json:"metadata,omitempty"`
	Image       *string           `json:"image,omitempty"`
	SavedState  *SavedState       `json:"savedState"`
	Article     *Article          `json:"article,omitempty"`
	Links       map[string]string `json:"links,omitempty"`
}

type EntrySource struct {
	FeedURL    string  `json:"feedUrl"`
	Title      *string `json:"title"`
	SiteURL    *string `json:"siteUrl"`
	FaviconURL *string `json:"faviconUrl"`
	Rkey       string  `json:"rkey"`
	Primary    bool    `json:"primary,omitzero"`
}

type SavedState struct {
	Rkey    string   `json:"rkey"`
	Tags    []string `json:"tags,omitempty"`
	SavedAt string   `json:"savedAt"`
}

type ReadablePost struct {
	ID            int64
	URL           string
	PublishedAt   *time.Time
	ContentHTML   *string
	ExtractedBody *string
	ImageURL      string
	MediaImages   []string
	Followed      bool
}

type postRow struct {
	ID                int64
	FeedID            int64
	Slug              string
	URL               string `db:"url"`
	Title             *string
	ContentHTML       *string `db:"content_html"`
	ContentType       string
	PublishedAt       *time.Time
	Metadata          *db.JSON[map[string]any]
	ExtractedBody     *string
	Rkey              string
	IsPrimary         bool
	SubscriptionTitle *string
	FeedURL           string `db:"feed_url"`
	CatalogTitle      *string
	SiteURL           *string `db:"site_url"`
	IconURL           *string `db:"icon_url"`
}

func DigestDay(requested, zone string, now time.Time) (string, time.Time, time.Time) {
	loc := Location(zone)
	today := now.In(loc).Format(dateLayout)
	day, err := time.ParseInLocation(dateLayout, requested, loc)
	if err != nil || requested > today {
		day, _ = time.ParseInLocation(dateLayout, today, loc)
	}
	return day.Format(dateLayout), day.UTC(), day.AddDate(0, 0, 1).UTC()
}

func IsDigestDate(value string) bool {
	_, err := time.Parse(dateLayout, value)
	return err == nil
}

func Location(zone string) *time.Location {
	if zone == "" || zone == "Local" {
		return time.UTC
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return time.UTC
	}
	return loc
}

func DigestEntries(ctx context.Context, userID int64, start, end time.Time) ([]Entry, error) {
	rows, err := followedPosts(userID).
		WhereGe("e.published_at", start.UTC()).
		WhereLt("e.published_at", end.UTC()).
		OrderByDesc("e.published_at").
		OrderByDesc("e.id").
		Get[postRow](ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.listed())
	}
	return out, nil
}

type Listed struct {
	At      time.Time
	Primary bool
	Entry   any
}

func DigestOrder(items []Listed) []any {
	slices.SortStableFunc(items, func(a, b Listed) int {
		if a.Primary != b.Primary {
			if a.Primary {
				return -1
			}
			return 1
		}
		return b.At.Compare(a.At)
	})
	out := make([]any, 0, len(items))
	for _, item := range items {
		out = append(out, item.Entry)
	}
	return out
}

func ListedPosts(entries []Entry) []Listed {
	out := make([]Listed, 0, len(entries))
	for _, entry := range entries {
		at, _ := time.Parse(time.RFC3339, entry.PublishedAt)
		out = append(out, Listed{At: at, Primary: entry.Source.Primary, Entry: entry})
	}
	return out
}

func FindReadablePost(ctx context.Context, userID int64, slug string) (*ReadablePost, error) {
	row, err := readableRow(ctx, userID, slug)
	if row == nil {
		return nil, err
	}
	return &ReadablePost{
		ID: row.ID, URL: row.URL, PublishedAt: row.PublishedAt,
		ContentHTML: row.ContentHTML, ExtractedBody: row.ExtractedBody, ImageURL: row.imageURL(),
		MediaImages: row.mediaImages(), Followed: row.Rkey != "",
	}, nil
}

func ReaderEntry(ctx context.Context, userID int64, slug string) (*Entry, error) {
	row, err := readableRow(ctx, userID, slug)
	if row == nil {
		return nil, err
	}
	entry := row.entry()
	entry.Source.Primary = false
	shared, err := sharesItsPage(ctx, *row)
	if err != nil {
		return nil, err
	}
	entry.Article = articleChoice(row.ContentType, row.URL, deref(row.SiteURL), row.ContentHTML, row.ExtractedBody, shared)
	if entry.Article == nil {
		entry.Body = shownBody(row.ContentHTML, row.ExtractedBody, nil)
	}
	entry.Links, err = feedLinks(ctx, userID, *row)
	if err != nil {
		return nil, err
	}
	entry.SavedState, err = savedState(ctx, userID, row.URL)
	return &entry, err
}

func MarkPostOpened(ctx context.Context, userID int64, slug string) (bool, error) {
	post, err := FindReadablePost(ctx, userID, slug)
	if post == nil {
		return false, err
	}
	_, err = db.Table("entry_opens").InsertOrIgnore(ctx, db.Values{"user_id": userID, "feed_entry_id": post.ID, "opened_at": date.Now(ctx).UTC()})
	return err == nil, err
}

func ExtractArticle(ctx context.Context, rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	return extractReadable(ctx, services.From(ctx).SafeHTTP(), u)
}

func StoreExtractedBody(ctx context.Context, postID int64, body string) error {
	_, err := db.Table("feed_entries").WhereEq("id", postID).Update(ctx, db.Values{"extracted_body": body})
	return err
}

func readableRow(ctx context.Context, userID int64, slug string) (*postRow, error) {
	row, err := readablePosts(userID).WhereEq("e.slug", slug).First[postRow](ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func readablePosts(userID int64) *db.Query {
	saved := db.Table("saves as v").WhereEq("v.user_id", userID).WhereColumn("v.item_url", "=", "e.url")
	return posts(userID).WhereGroup(func(q *db.Query) *db.Query {
		return q.WhereNotNull("s.id").OrWhereGroup(func(q *db.Query) *db.Query { return q.WhereExists(saved) })
	})
}

func followedPosts(userID int64) *db.Query {
	return posts(userID).WhereNotNull("s.id")
}

func posts(userID int64) *db.Query {
	return db.Table("feed_entries as e").
		Join("feeds as f", "f.id", "=", "e.feed_id").
		LeftJoinOn("subscriptions as s", func(q *db.Query) *db.Query {
			return q.WhereColumn("s.feed_id", "=", "e.feed_id").WhereEq("s.user_id", userID)
		}).
		Select(
			"e.id", "e.feed_id", "e.slug", "e.url", "e.title", "e.content_html", "e.content_type", "e.published_at", "e.metadata", "e.extracted_body",
			"s.title as subscription_title",
			"f.feed_url", "f.title as catalog_title", "f.site_url", "f.icon_url",
		).
		SelectRaw("coalesce(s.rkey, '') as rkey, coalesce(s.is_primary, false) as is_primary")
}

func savedState(ctx context.Context, userID int64, itemURL string) (*SavedState, error) {
	type saveRow struct {
		Rkey      string
		Tags      db.JSON[[]string]
		CreatedAt time.Time
	}
	row, err := db.Table("saves").WhereEq("user_id", userID).WhereEq("item_url", itemURL).
		Select("rkey", "tags", "created_at").First[saveRow](ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &SavedState{Rkey: row.Rkey, Tags: row.Tags.V, SavedAt: row.CreatedAt.UTC().Format(time.RFC3339)}, nil
}

func (row postRow) listed() Entry {
	entry := row.entry()
	if row.imageURL() != "" {
		entry.Image = new("/api/entries/" + url.PathEscape(row.Slug) + "/image")
	}
	return entry
}

func (row postRow) entry() Entry {
	title := row.SubscriptionTitle
	if title == nil || *title == "" {
		title = row.CatalogTitle
	}
	icon := row.IconURL
	if icon != nil && *icon == "" {
		icon = nil
	}
	return Entry{
		ID:          row.ID,
		EntrySlug:   row.Slug,
		Title:       row.Title,
		URL:         row.URL,
		ContentType: row.ContentType,
		PublishedAt: formatTime(row.PublishedAt),
		Source:      EntrySource{FeedURL: row.FeedURL, Title: title, SiteURL: row.SiteURL, FaviconURL: icon, Rkey: row.Rkey, Primary: row.IsPrimary},
		Body:        row.ContentHTML,
		Metadata:    row.metadataText(),
	}
}

func (row postRow) metadataText() *string {
	if row.Metadata == nil || row.Metadata.V == nil {
		return nil
	}
	raw, err := json.Marshal(row.Metadata.V, json.Deterministic(true))
	if err != nil {
		return nil
	}
	return new(string(raw))
}

func (row postRow) imageURL() string {
	if row.Metadata == nil {
		return ""
	}
	image, _ := row.Metadata.V["image"].(string)
	return ResolveImageURL(image, row.URL)
}

func (row postRow) mediaImages() []string {
	if row.Metadata == nil {
		return nil
	}
	list, _ := row.Metadata.V["images"].([]any)
	images := make([]string, 0, len(list))
	for _, image := range list {
		if src, ok := image.(string); ok {
			images = append(images, src)
		}
	}
	return images
}

func ResolveImageURL(raw, entryURL string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	ref, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if base, err := url.Parse(entryURL); err == nil {
		ref = base.ResolveReference(ref)
	}
	if (ref.Scheme != "http" && ref.Scheme != "https") || ref.Host == "" {
		return ""
	}
	return ref.String()
}
