package actions

import (
	"context"
	"net/url"
	"sort"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/task"

	"app/feedfinder"
	"app/fetcher"
	"app/lexicon"
	"app/models"
	"app/services"
)

const (
	KindRSS                       = "rss"
	KindStandard                  = "standardfeed"
	mutedAfterConsecutiveFailures = 20
	sourceEntriesLimit            = 200
	httpsProbeTimeout             = 5 * time.Second
)

type Source struct {
	Rkey            string           `json:"rkey"`
	Kind            string           `json:"kind"`
	FeedURL         string           `json:"feedUrl"`
	Publication     string           `json:"publication,omitempty"`
	Title           string           `json:"title,omitempty"`
	SiteURL         string           `json:"siteUrl,omitempty"`
	FaviconURL      string           `json:"faviconUrl,omitempty"`
	Frequency       string           `json:"frequency,omitempty"`
	LastPublishedAt string           `json:"lastPublishedAt,omitempty"`
	LastFetchedAt   string           `json:"lastFetchedAt,omitempty"`
	FetchStatus     string           `json:"fetchStatus,omitempty"`
	NextFetchAt     string           `json:"nextFetchAt,omitempty"`
	YouTubeOutage   bool             `json:"youtubeOutage,omitzero"`
	Muted           bool             `json:"muted,omitzero"`
	Primary         bool             `json:"primary"`
	Tags            []string         `json:"tags,omitempty"`
	Generated       *GeneratedHealth `json:"generated,omitempty"`
}

type GeneratedHealth struct {
	Health       string `json:"health"`
	HealthReason string `json:"healthReason"`
}

type SourceDetail struct {
	Source
	TotalEntries int64 `json:"totalEntries"`
	SavedByYou   int64 `json:"savedByYou"`
}

type SourceEntry struct {
	ID          int64  `json:"id"`
	EntrySlug   string `json:"entrySlug"`
	Title       string `json:"title"`
	URL         string `json:"url,omitempty"`
	ContentType string `json:"contentType"`
	PublishedAt string `json:"publishedAt"`
}

type sourceRow struct {
	Rkey                string
	FeedID              int64
	FeedURL             string
	Kind                string
	Title               *string
	IsPrimary           bool
	Tags                db.JSON[[]string]
	SiteURL             *string
	IconURL             *string
	CatalogTitle        *string
	LastFetchedAt       *time.Time
	NextFetchAt         *time.Time
	ConsecutiveFailures int64
	LoneFailures        int64
	ChannelGoneAt       *time.Time
	LastPublishedAt     *time.Time
	FirstPublishedAt    *time.Time
	Count7d             int64 `db:"count_7d"`
	Count28d            int64 `db:"count_28d"`
	Count56d            int64 `db:"count_56d"`
	Count84d            int64 `db:"count_84d"`
	TotalEntries        int64
	SavedByYou          int64
	WebHealth           *string
	WebHealthReason     *string
}

const sourceSelect = `
SELECT
    s.rkey, f.id AS feed_id, f.feed_url, s.kind, s.title, s.is_primary, s.tags,
    f.site_url, f.icon_url, f.title AS catalog_title,
    f.last_fetched_at, f.next_fetch_at, f.consecutive_failures, f.lone_failures, f.channel_gone_at,
    stats.last_published_at, stats.first_published_at,
    stats.count_7d, stats.count_28d, stats.count_56d, stats.count_84d, stats.total_entries,
    (SELECT count(*) FROM saves sv WHERE sv.user_id = s.user_id AND sv.feed_url = f.feed_url) AS saved_by_you,
    ws.health AS web_health, ws.health_reason AS web_health_reason
FROM subscriptions s
JOIN feeds f ON f.id = s.feed_id
CROSS JOIN LATERAL (
    SELECT
        max(e.published_at) AS last_published_at,
        min(e.published_at) AS first_published_at,
        count(*) FILTER (WHERE e.published_at >= ? AND e.published_at < ?) AS count_7d,
        count(*) FILTER (WHERE e.published_at >= ? AND e.published_at < ?) AS count_28d,
        count(*) FILTER (WHERE e.published_at >= ? AND e.published_at < ?) AS count_56d,
        count(*) FILTER (WHERE e.published_at >= ? AND e.published_at < ?) AS count_84d,
        count(*) AS total_entries
    FROM feed_entries e WHERE e.feed_id = f.id
) stats
LEFT JOIN web_sources ws ON ws.id = CASE
    WHEN starts_with(f.feed_url, ?::text) THEN substr(f.feed_url, length(?::text) + 1)
    WHEN starts_with(f.feed_url, ?::text) THEN substr(f.feed_url, length(?::text) + 1)
END
`

func sourceArgs(ctx context.Context, now time.Time) []any {
	current, legacy := generatedFeedPrefixes(ctx)
	args := make([]any, 0, 12)
	for _, days := range []int{7, 28, 56, 84} {
		args = append(args, now.AddDate(0, 0, -days), now)
	}
	return append(args, current, current, legacy, legacy)
}

func Sources(ctx context.Context, userID int64) ([]Source, error) {
	now := date.Now(ctx).UTC()
	rows, err := db.Select[sourceRow](ctx, sourceSelect+`
WHERE s.user_id = ?
ORDER BY lower(COALESCE(NULLIF(s.title, ''), f.title, f.feed_url)) ASC`, append(sourceArgs(ctx, now), userID)...)
	if err != nil {
		return nil, err
	}
	down, err := youtubeDown(ctx, now)
	if err != nil {
		return nil, err
	}
	out := make([]Source, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.source(now, down))
	}
	return out, nil
}

func FindSource(ctx context.Context, userID int64, rkey string) (*SourceDetail, error) {
	now := date.Now(ctx).UTC()
	row, err := db.SelectOne[sourceRow](ctx, sourceSelect+`
WHERE s.user_id = ? AND s.rkey = ?`, append(sourceArgs(ctx, now), userID, rkey)...)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	down, err := youtubeDown(ctx, now)
	if err != nil {
		return nil, err
	}
	return &SourceDetail{Source: row.source(now, down), TotalEntries: row.TotalEntries, SavedByYou: row.SavedByYou}, nil
}

func SourceEntries(ctx context.Context, userID int64, rkey string) ([]SourceEntry, error) {
	type entryRow struct {
		ID          int64
		Slug        string
		Title       *string
		URL         string `db:"url"`
		ContentType string
		PublishedAt *time.Time
	}
	rows, err := db.Table("subscriptions as s").
		Join("feed_entries as e", "e.feed_id", "=", "s.feed_id").
		Select("e.id", "e.slug", "e.title", "e.url", "e.content_type", "e.published_at").
		WhereEq("s.user_id", userID).
		WhereEq("s.rkey", rkey).
		OrderByRaw("e.published_at desc nulls last").
		OrderByDesc("e.id").
		Limit(sourceEntriesLimit).
		Get[entryRow](ctx)
	if err != nil {
		return nil, err
	}
	out := make([]SourceEntry, 0, len(rows))
	for _, row := range rows {
		out = append(out, SourceEntry{
			ID:          row.ID,
			EntrySlug:   row.Slug,
			Title:       deref(row.Title),
			URL:         row.URL,
			ContentType: row.ContentType,
			PublishedAt: formatTime(row.PublishedAt),
		})
	}
	return out, nil
}

func SourceTags(ctx context.Context, userID int64) ([]string, error) {
	lists, err := model.Query[models.Subscription]().WhereEq("user_id", userID).OrderBy("rkey").Pluck[db.JSON[[]string]](ctx, "tags")
	if err != nil {
		return nil, err
	}
	seen := map[string]struct{}{}
	out := []string{}
	for _, list := range lists {
		for _, tag := range list.V {
			key := strings.ToLower(tag)
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, tag)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out, nil
}

func youtubeDown(ctx context.Context, now time.Time) (bool, error) {
	cutoff, err := time.Parse(time.RFC3339, feedfinder.YouTubeOutageCutoff(now))
	if err != nil {
		return false, err
	}
	type health struct {
		Total   int64
		Failing int64
	}
	feeds, err := db.SelectOne[health](ctx, `
SELECT count(*) AS total, count(*) FILTER (WHERE consecutive_failures > 0) AS failing
FROM feeds
WHERE orphaned_at IS NULL AND channel_gone_at IS NULL
  AND NOT (consecutive_failures > 0 AND COALESCE(last_fetched_at, created_at) < ?)
  AND (starts_with(feed_url, ?::text) OR starts_with(feed_url, ?::text))`,
		cutoff, "https://www.youtube.com/feeds/videos.xml?", "https://youtube.com/feeds/videos.xml?")
	if err != nil {
		return false, err
	}
	return feedfinder.YouTubeFeedsDown(feeds.Total, feeds.Failing), nil
}

func (row sourceRow) source(now time.Time, youtubeDown bool) Source {
	title := deref(row.Title)
	if title == "" {
		title = deref(row.CatalogTitle)
	}
	out := Source{
		Rkey:            row.Rkey,
		Kind:            wireKind(row.Kind),
		FeedURL:         row.FeedURL,
		Title:           title,
		SiteURL:         deref(row.SiteURL),
		FaviconURL:      deref(row.IconURL),
		Frequency:       frequencyBucket(row.FirstPublishedAt, row.Count7d, row.Count28d, row.Count56d, row.Count84d, now),
		LastPublishedAt: formatTime(row.LastPublishedAt),
		LastFetchedAt:   formatTime(row.LastFetchedAt),
		Muted:           row.muted(),
		Primary:         row.IsPrimary,
		Tags:            row.Tags.V,
		FetchStatus:     "waiting",
	}
	if out.Kind == KindStandard {
		out.Publication = row.FeedURL
	}
	if out.LastFetchedAt != "" {
		out.FetchStatus = "ready"
	}
	if row.ConsecutiveFailures > 0 {
		out.FetchStatus = "unavailable"
		out.NextFetchAt = formatTime(row.NextFetchAt)
		out.YouTubeOutage = youtubeDown && feedfinder.IsYouTubeFeedURL(row.FeedURL) && !out.Muted
	}
	if row.WebHealth != nil {
		out.Generated = &GeneratedHealth{Health: *row.WebHealth, HealthReason: deref(row.WebHealthReason)}
	}
	return out
}

func (row sourceRow) muted() bool {
	if feedfinder.IsYouTubeFeedURL(row.FeedURL) {
		return row.ChannelGoneAt != nil || row.LoneFailures >= feedfinder.YouTubeMutedAfterLoneFailures
	}
	return row.ConsecutiveFailures >= mutedAfterConsecutiveFailures
}

func frequencyBucket(oldest *time.Time, c7, c28, c56, c84 int64, now time.Time) string {
	if oldest == nil {
		return "noPosts"
	}
	switch {
	case c7 >= 5:
		return "daily"
	case c28 >= 3:
		return "weekly"
	case c56 >= 3:
		return "biweekly"
	case c84 >= 2:
		return "monthly"
	}
	if now.Sub(*oldest) <= 30*24*time.Hour {
		return "new"
	}
	return "irregular"
}

func generatedFeedPrefixes(ctx context.Context) (string, string) {
	base := strings.TrimSuffix(config.From(ctx).App.URL, "/")
	return base + "/feed/", base + "/web/"
}

func preferHTTPS(ctx context.Context, feedURLs ...string) []string {
	ctx, cancel := context.WithTimeout(ctx, httpsProbeTimeout)
	defer cancel()
	f := services.From(ctx).Fetcher
	preferred := make([]string, len(feedURLs))
	indexes := make([]int, len(feedURLs))
	for i, u := range feedURLs {
		preferred[i], indexes[i] = u, i
	}
	_ = task.Each(ctx, indexes, fetcher.WorkerPoolSize, func(ctx context.Context, i int) error {
		preferred[i] = f.PreferHTTPS(ctx, feedURLs[i])
		return nil
	})
	return preferred
}

func feedAliases(ctx context.Context, feedURL string) []string {
	aliases := feedfinder.SameYouTubeFeedURLs(feedURL)
	current, legacy := generatedFeedPrefixes(ctx)
	for _, prefix := range []string{current, legacy} {
		if id, ok := strings.CutPrefix(feedURL, prefix); ok && id != "" && !strings.Contains(id, "/") {
			aliases = append(aliases, current+id, legacy+id)
		}
	}
	return aliases
}

func wireKind(kind string) string {
	if kind == KindStandard {
		return KindStandard
	}
	return KindRSS
}

func sourceUnion(kind, key, siteURL string) map[string]any {
	if kind == KindStandard {
		return map[string]any{"$type": lexicon.SourceStandard, "publication": key}
	}
	source := map[string]any{"$type": lexicon.SourceRSS, "feedUrl": key}
	if siteURL != "" {
		source["siteUrl"] = siteURL
	}
	return source
}

func siblingKey(rawURL string) string {
	if rawURL == "" {
		return ""
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return ""
	}
	host := strings.TrimPrefix(strings.ToLower(u.Host), "www.")
	return host + strings.TrimRight(u.Path, "/")
}

func rssSiblingKey(siteURL, feedURL string) string {
	if key := siblingKey(siteURL); key != "" {
		return key
	}
	u, err := url.Parse(feedURL)
	if err != nil || u.Host == "" {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Host), "www.")
}

func sourceSiblingKey(kind, feedURL, siteURL string) string {
	if kind == KindStandard {
		return siblingKey(siteURL)
	}
	return rssSiblingKey(siteURL, feedURL)
}

const (
	maxTags     = 10
	maxTagRunes = 64
)

func normalizeTags(in []string) []string {
	out := []string{}
	seen := make(map[string]struct{}, len(in))
	for _, t := range in {
		t = strings.TrimSpace(t)
		if t == "" || len([]rune(t)) > maxTagRunes {
			continue
		}
		key := strings.ToLower(t)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, t)
		if len(out) == maxTags {
			break
		}
	}
	return out
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func formatTime(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

const fetchRunWindow = time.Minute

func PendingFetches(ctx context.Context, userID int64) (int64, error) {
	count, err := model.Query[models.SyncRun]().
		WhereEq("user_id", userID).
		WhereEq("kind", models.SyncRunFetchFeed).
		WhereIn("status", activeRunStatuses).
		WhereGt("started_at", date.Now(ctx).UTC().Add(-fetchRunWindow)).
		Count(ctx)
	return int64(count), err
}
