package syncengine

import (
	"context"
	"crypto/sha256"
	"errors"
	"html"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/microcosm-cc/bluemonday"
	"github.com/mmcdole/gofeed"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/task"

	"app/backoff"
	"app/favicon"
	"app/feedfinder"
	"app/fetcher"
	"app/models"
	"app/services"
	"app/standardfeed"
)

const (
	iconRefreshAfter   = 30 * 24 * time.Hour
	httpsRecheckAfter  = 30 * 24 * time.Hour
	youtubeRetry       = 15 * time.Minute
	furthestAheadOfUTC = 14 * time.Hour
	furthestBehindUTC  = 12 * time.Hour
)

var feedBackoff = backoff.Policy{Steps: []time.Duration{5 * time.Minute, 15 * time.Minute, time.Hour, 6 * time.Hour, 24 * time.Hour}}

var sanitizer = bluemonday.UGCPolicy()

type StandardSource interface {
	GetPublication(ctx context.Context, uri string) (*standardfeed.Publication, error)
	ListDocuments(ctx context.Context, pubURI string) ([]standardfeed.Document, error)
}

type Pipeline struct {
	Fetcher        *fetcher.Fetcher
	Standard       StandardSource
	Favicon        func(ctx context.Context, siteURL string) (string, error)
	YouTubeHandle  func(ctx context.Context, channelURL string) (string, error)
	YouTubeGone    func(ctx context.Context, channelURL string) (bool, error)
	UndatedHistory func(feedURL string) bool
}

func EntrySlug(feedURL, guid string) string {
	digest := sha256.Sum256([]byte(feedURL + "|" + guid))
	const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	out := make([]byte, 10)
	for i := range out {
		out[i] = alphabet[digest[i]%62]
	}
	return string(out)
}

func (p Pipeline) Fetch(ctx context.Context, feedURL string) error {
	p = p.withDefaults(ctx)
	if strings.HasPrefix(feedURL, "at://") {
		return p.fetchStandardfeed(ctx, feedURL)
	}
	return p.fetchFeed(ctx, feedURL)
}

func (p Pipeline) withDefaults(ctx context.Context) Pipeline {
	svc := services.From(ctx)
	if p.Fetcher == nil {
		p.Fetcher = svc.Fetcher
	}
	if p.Standard == nil {
		p.Standard = svc.Publications
	}
	if p.Favicon == nil {
		p.Favicon = func(ctx context.Context, siteURL string) (string, error) {
			return favicon.Discover(ctx, svc.SafeClient, siteURL)
		}
	}
	if p.YouTubeHandle == nil {
		p.YouTubeHandle = func(ctx context.Context, channelURL string) (string, error) {
			return feedfinder.YouTubeHandleURL(ctx, svc.SafeClient, channelURL)
		}
	}
	if p.YouTubeGone == nil {
		p.YouTubeGone = func(ctx context.Context, channelURL string) (bool, error) {
			return feedfinder.YouTubeChannelGone(ctx, svc.SafeClient, channelURL)
		}
	}
	if p.UndatedHistory == nil {
		p.UndatedHistory = svc.UndatedHistory
	}
	return p
}

func (p Pipeline) fetchFeed(ctx context.Context, feedURL string) error {
	existing, err := model.Query[models.Feed]().WhereEq("feed_url", feedURL).First(ctx)
	if err != nil && !db.IsNotFound(err) {
		return err
	}
	state := fetcher.FeedState{}
	if existing.Etag != nil {
		state.ETag = *existing.Etag
	}
	if existing.LastModified != nil {
		state.LastModified = *existing.LastModified
	}

	if existing.NextFetchAt != nil && date.Now(ctx).Before(*existing.NextFetchAt) {
		slog.DebugContext(ctx, "feedpipeline: skipping fetch, feed in backoff", "url", feedURL, "next_fetch_at", existing.NextFetchAt)
		return nil
	}

	checksHTTPS := strings.HasPrefix(feedURL, "http://") && (existing.HTTPSCheckedAt == nil || date.Now(ctx).Sub(*existing.HTTPSCheckedAt) >= httpsRecheckAfter)
	var (
		res         *fetcher.Result
		servesHTTPS bool
	)
	_ = task.Run(ctx,
		func(ctx context.Context) error {
			res, err = p.Fetcher.Fetch(ctx, feedURL, state)
			return nil
		},
		func(ctx context.Context) error {
			if checksHTTPS {
				servesHTTPS = p.Fetcher.PreferHTTPS(ctx, feedURL) != feedURL
			}
			return nil
		},
	)
	if checksHTTPS {
		defer recordHTTPSCheck(ctx, feedURL, servesHTTPS)
	}
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			p.recordFetchFailure(ctx, feedURL, existing, err)
		}
		return err
	}

	now := date.Now(ctx)
	fetchState := db.Values{
		"etag":                 nilIfEmpty(res.ETag),
		"last_modified":        nilIfEmpty(res.LastModified),
		"last_fetched_at":      now,
		"updated_at":           now,
		"consecutive_failures": 0,
		"next_fetch_at":        nil,
		"lone_failures":        0,
		"channel_gone_at":      nil,
	}

	if res.NotModified || res.Feed == nil {
		if _, err := db.Table("feeds").WhereEq("feed_url", feedURL).Update(ctx, fetchState); err != nil {
			slog.WarnContext(ctx, "feedpipeline: fetch state update failed", "url", feedURL, "err", err)
		}
		return nil
	}

	feedSite := strings.TrimSpace(res.Feed.Link)
	if feedSite == "" {
		feedSite = feedfinder.YouTubeChannelURL(feedURL)
	}
	if feedSite == "" {
		feedSite = origin(feedURL)
	}

	storedSite := feedSite
	channel := feedfinder.YouTubeChannelURL(feedURL)
	if channel == "" {
		channel = feedfinder.YouTubeChannelURL(feedSite)
	}
	if channel != "" {
		storedSite = channel
		if existing.SiteURL != nil && feedfinder.IsYouTubeHandleURL(*existing.SiteURL) {
			storedSite = ""
		} else if handle, err := p.YouTubeHandle(ctx, channel); err != nil {
			slog.WarnContext(ctx, "feedpipeline: YouTube handle lookup failed", "channel", channel, "err", err)
		} else if handle != "" {
			storedSite = handle
		}
	}

	var iconURL string
	if feedSite != "" && shouldDiscoverIcon(existing, now) {
		if u, err := p.Favicon(ctx, feedSite); err == nil && u != "" {
			iconURL = u
		} else if err != nil {
			slog.WarnContext(ctx, "feedpipeline: favicon discovery failed", "site", feedSite, "err", err)
		}
	}

	keepUndated := existing.LastFetchedAt == nil || (p.UndatedHistory != nil && p.UndatedHistory(feedURL))
	return db.Transaction(ctx, func(ctx context.Context) error {
		feedID, err := upsertFeed(ctx, catalogFeed{URL: feedURL, SiteURL: nilIfEmpty(storedSite)}, now)
		if err != nil {
			return err
		}
		bestEffort(ctx, "fetch state update", feedURL, func(ctx context.Context) error {
			_, err := db.Table("feeds").WhereEq("id", feedID).Update(ctx, fetchState)
			return err
		})
		if iconURL != "" {
			bestEffort(ctx, "icon persist", feedURL, func(ctx context.Context) error {
				_, err := db.Table("feeds").WhereEq("id", feedID).Update(ctx, db.Values{"icon_url": iconURL, "icon_fetched_at": now, "updated_at": now})
				return err
			})
		}

		for _, item := range res.Feed.Items {
			guid := chooseGUID(item)
			if guid == "" {
				continue
			}
			entry := feedEntry{
				feedID:      feedID,
				guid:        guid,
				slug:        EntrySlug(feedURL, guid),
				url:         item.Link,
				title:       nilIfEmpty(strings.TrimSpace(html.UnescapeString(item.Title))),
				contentHTML: nilIfEmpty(sanitizer.Sanitize(chooseBody(item))),
				contentType: classifyContentType(feedURL, item),
				fetchedAt:   now,
				metadata:    buildMetadata(item),
				keepUndated: keepUndated,
			}
			entry.placeDate(chooseTime(item), existing.LastFetchedAt != nil, now)
			bestEffort(ctx, "entry upsert", feedURL, entry.upsert)
		}
		return nil
	})
}

type feedEntry struct {
	feedID      int64
	guid        string
	slug        string
	url         string
	title       *string
	contentHTML *string
	contentType string
	publishedAt *time.Time
	dateFrom    *time.Time
	dateUntil   *time.Time
	fetchedAt   time.Time
	metadata    map[string]any
	keepUndated bool
}

func (e *feedEntry) placeDate(published time.Time, foundBefore bool, now time.Time) {
	if day, ok := dateOnly(published); ok {
		from, until := day.Add(-furthestAheadOfUTC), day.Add(24*time.Hour+furthestBehindUTC)
		noonUTC := day.Add(12 * time.Hour)
		foundByALaterFetch := foundBefore && !now.Before(from) && now.Before(until)
		published = noonUTC
		if foundByALaterFetch || now.Before(noonUTC) {
			published = now
		}
		e.dateFrom, e.dateUntil = &from, &until
	}
	if !published.IsZero() {
		utc := published.UTC()
		e.publishedAt = &utc
	}
}

func (e feedEntry) upsert(ctx context.Context) error {
	var metadata any
	if len(e.metadata) > 0 {
		metadata = db.NewJSON(e.metadata)
	}
	publishedAt := db.Raw(`coalesce(
	(select published_at from feed_entries where feed_id = ? and guid = ? and published_at >= cast(? as timestamp) and published_at < cast(? as timestamp)),
	least(cast(? as timestamp), (select published_at from feed_entries where feed_id = ? and guid = ?)),
	case when ? or exists (select 1 from feed_entries where feed_id = ? and guid = ?) then null else cast(? as timestamp) end
)`,
		e.feedID, e.guid, e.dateFrom, e.dateUntil,
		e.publishedAt, e.feedID, e.guid,
		e.keepUndated, e.feedID, e.guid, e.fetchedAt,
	)
	_, err := db.Table("feed_entries").UpsertSet(ctx,
		[]db.Values{{
			"feed_id":      e.feedID,
			"guid":         e.guid,
			"slug":         e.slug,
			"url":          e.url,
			"title":        e.title,
			"content_html": e.contentHTML,
			"content_type": e.contentType,
			"published_at": publishedAt,
			"fetched_at":   e.fetchedAt,
			"metadata":     metadata,
		}},
		[]string{"feed_id", "guid"},
		db.Values{
			"url":          db.Excluded("url"),
			"title":        db.Excluded("title"),
			"content_html": db.Excluded("content_html"),
			"content_type": db.Excluded("content_type"),
			"published_at": db.Excluded("published_at"),
			"fetched_at":   db.Excluded("fetched_at"),
			"metadata":     db.Excluded("metadata"),
		},
	)
	return err
}

func bestEffort(ctx context.Context, what, feedURL string, write func(ctx context.Context) error) {
	if err := db.Transaction(ctx, write); err != nil {
		slog.WarnContext(ctx, "feedpipeline: "+what+" failed", "url", feedURL, "err", err)
	}
}

func chooseGUID(item *gofeed.Item) string {
	if g := strings.TrimSpace(item.GUID); g != "" {
		return g
	}
	return strings.TrimSpace(item.Link)
}

func chooseTime(item *gofeed.Item) time.Time {
	// gofeed's Atom translator fills PublishedParsed from UpdatedParsed when an entry has no parsed publication date.
	// https://github.com/mmcdole/gofeed/blob/v1.5.0/translator.go#L643-L646
	if t, ok := parseRawDate(item.Published); ok {
		return t
	}
	if item.PublishedParsed != nil {
		return *item.PublishedParsed
	}
	if item.UpdatedParsed != nil {
		return *item.UpdatedParsed
	}
	if t, ok := parseRawDate(item.Updated); ok {
		return t
	}
	return time.Time{}
}

func dateOnly(t time.Time) (time.Time, bool) {
	if t.IsZero() || t.Hour() != 0 || t.Minute() != 0 || t.Second() != 0 || t.Nanosecond() != 0 {
		return time.Time{}, false
	}
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC), true
}

const blueskyPubDate = "2 Jan 2006 15:04 -0700"

var extraDateFormats = []string{
	blueskyPubDate,
	"Mon, 2 Jan 2006 15:04:05 -0700",
}

func parseRawDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	if day, clock, ok := strings.Cut(s, "T"); ok {
		if t, err := time.Parse(time.RFC3339, strings.TrimSpace(day)+"T"+clock); err == nil {
			return t, true
		}
	}
	for _, f := range extraDateFormats {
		if t, err := time.Parse(f, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func chooseBody(item *gofeed.Item) string {
	if c := strings.TrimSpace(item.Content); c != "" {
		return c
	}
	return strings.TrimSpace(item.Description)
}

func classifyContentType(feedURL string, item *gofeed.Item) string {
	if u, err := url.Parse(feedURL); err == nil {
		host := strings.ToLower(u.Host)
		if strings.Contains(host, "youtube.com") || strings.Contains(host, "youtu.be") {
			return "video"
		}
	}
	for _, enc := range item.Enclosures {
		if strings.HasPrefix(strings.ToLower(enc.Type), "video/") {
			return "video"
		}
	}
	if strings.TrimSpace(item.Title) == "" {
		return "microblog"
	}
	return "blogpost"
}

func buildMetadata(item *gofeed.Item) map[string]any {
	out := map[string]any{}
	if len(item.Authors) > 0 && item.Authors[0] != nil && item.Authors[0].Name != "" {
		out["author"] = item.Authors[0].Name
	}
	if item.Image != nil && item.Image.URL != "" {
		out["image"] = item.Image.URL
	}
	if len(item.Enclosures) > 0 {
		enc := item.Enclosures[0]
		out["enclosure"] = map[string]any{"url": enc.URL, "type": enc.Type}
	}
	if images := mediaImages(item); len(images) > 0 {
		out["images"] = images
	}
	return out
}

const maxMediaImages = 20

func mediaImages(item *gofeed.Item) []string {
	var images []string
	add := func(src string) {
		src = strings.TrimSpace(src)
		if src != "" && len(images) < maxMediaImages && !slices.Contains(images, src) {
			images = append(images, src)
		}
	}
	for _, c := range item.Extensions["media"]["content"] {
		if c.Attrs["medium"] == "image" || strings.HasPrefix(strings.ToLower(c.Attrs["type"]), "image/") {
			add(c.Attrs["url"])
		}
	}
	if len(images) > 0 {
		return images
	}
	for _, enc := range item.Enclosures {
		if strings.HasPrefix(strings.ToLower(enc.Type), "image/") {
			add(enc.URL)
		}
	}
	return images
}

func shouldDiscoverIcon(f models.Feed, now time.Time) bool {
	if f.IconURL == nil || *f.IconURL == "" || f.IconFetchedAt == nil {
		return true
	}
	return now.Sub(*f.IconFetchedAt) > iconRefreshAfter
}

func (p Pipeline) recordFetchFailure(ctx context.Context, feedURL string, prior models.Feed, fetchErr error) {
	now := date.Now(ctx)
	failures := prior.ConsecutiveFailures + 1
	lone, goneAt := prior.LoneFailures, prior.ChannelGoneAt
	delay := feedBackoff.Delay(int(failures))
	if feedfinder.IsYouTubeFeedURL(feedURL) {
		if youtubeUp(ctx) {
			lone++
			if channel := feedfinder.YouTubeChannelURL(feedURL); channel != "" && checksChannelPage(lone, goneAt) {
				if gone, err := p.YouTubeGone(ctx, channel); err != nil {
					slog.WarnContext(ctx, "feedpipeline: YouTube channel check failed", "channel", channel, "err", err)
				} else if !gone {
					goneAt = nil
				} else if goneAt == nil {
					goneAt = &now
				}
			}
		}
		delay = youtubeRetry
		if goneAt != nil || lone >= feedfinder.YouTubeMutedAfterLoneFailures {
			delay = feedBackoff.Cap()
		}
	}

	if httpErr, ok := errors.AsType[*fetcher.HTTPError](fetchErr); ok && httpErr.RetryAfter > 0 {
		delay = max(delay, min(httpErr.RetryAfter, feedBackoff.Cap()))
	}

	if _, err := db.Table("feeds").WhereEq("feed_url", feedURL).Update(ctx, db.Values{
		"consecutive_failures": failures,
		"lone_failures":        lone,
		"channel_gone_at":      goneAt,
		"next_fetch_at":        now.Add(delay),
		"updated_at":           now,
	}); err != nil {
		slog.WarnContext(ctx, "feedpipeline: failure state update failed", "url", feedURL, "err", err)
	}
}

func recordHTTPSCheck(ctx context.Context, feedURL string, servesHTTPS bool) {
	if ctx.Err() != nil {
		return
	}
	now := date.Now(ctx)
	if _, err := db.Table("feeds").WhereEq("feed_url", feedURL).Update(ctx, db.Values{"https_checked_at": now, "serves_https": servesHTTPS, "updated_at": now}); err != nil {
		slog.WarnContext(ctx, "feedpipeline: https check update failed", "url", feedURL, "err", err)
	}
}

func youtubeUp(ctx context.Context) bool {
	failingSince, err := time.Parse(time.RFC3339, feedfinder.YouTubeOutageCutoff(date.Now(ctx)))
	if err != nil {
		return false
	}
	type health struct {
		Total   int64
		Failing int64
	}
	feeds, err := db.SelectOne[health](ctx, `select count(*) as total, count(*) filter (where consecutive_failures > 0) as failing
from feeds
where orphaned_at is null and channel_gone_at is null
	and not (consecutive_failures > 0 and coalesce(last_fetched_at, created_at) < ?)
	and (feed_url like ? or feed_url like ?)`,
		failingSince, "https://www.youtube.com/feeds/videos.xml?%", "https://youtube.com/feeds/videos.xml?%")
	if err != nil {
		slog.WarnContext(ctx, "feedpipeline: YouTube feed health read failed", "err", err)
		return false
	}
	return !feedfinder.YouTubeFeedsDown(feeds.Total, feeds.Failing)
}

func checksChannelPage(lone int64, goneAt *time.Time) bool {
	secondLoneFailure := lone == 2
	return secondLoneFailure || lone >= feedfinder.YouTubeMutedAfterLoneFailures || goneAt != nil
}

func origin(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}
