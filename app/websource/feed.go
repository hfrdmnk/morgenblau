package websource

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/db"

	"app/models"
)

type rssDoc struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	Description string    `xml:"description"`
	Items       []rssItem `xml:"item"`
}

type rssItem struct {
	Title       string  `xml:"title"`
	Link        string  `xml:"link"`
	GUID        rssGUID `xml:"guid"`
	Description string  `xml:"description,omitempty"`
	PubDate     string  `xml:"pubDate,omitempty"`
}

type rssGUID struct {
	IsPermaLink string `xml:"isPermaLink,attr"`
	Value       string `xml:",chardata"`
}

const (
	feedPath       = "/feed/"
	legacyFeedPath = "/web/"
)

var FeedPaths = []string{feedPath, legacyFeedPath}

func feedID(path string) (string, bool) {
	for _, prefix := range FeedPaths {
		if id, ok := strings.CutPrefix(path, prefix); ok && id != "" && !strings.Contains(id, "/") {
			return id, true
		}
	}
	return "", false
}

const servedStampEvery = time.Hour

func (s *Service) FeedHandler() http.Handler { return feedHandler(false) }

func (s *Service) PublicFeedHandler() http.Handler { return feedHandler(true) }

func feedHandler(public bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := feedID(r.URL.Path)
		if !ok {
			http.NotFound(w, r)
			return
		}
		ctx := r.Context()
		src, err := findSource(ctx, id)
		if db.IsNotFound(err) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			laravel.Report(ctx, fmt.Errorf("web feed %s: load source: %w", id, err))
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if public {
			markServed(ctx, src)
		}
		rows, err := feedRows(ctx, &src, feedItems)
		if err != nil {
			laravel.Report(ctx, fmt.Errorf("web feed %s: load items: %w", id, err))
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		body, lastModified, err := renderRSS(src, rows)
		if err != nil {
			laravel.Report(ctx, fmt.Errorf("web feed %s: render: %w", id, err))
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		sum := sha256.Sum256(body)
		etag := `"` + hex.EncodeToString(sum[:16]) + `"`
		w.Header().Set("ETag", etag)
		w.Header().Set("Last-Modified", lastModified.Format(http.TimeFormat))
		if notModified(r, etag, lastModified) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
		_, _ = w.Write(body)
	})
}

func markServed(ctx context.Context, src models.WebSource) {
	at := now(ctx)
	if src.ServedAt != nil && at.Sub(*src.ServedAt) < servedStampEvery {
		return
	}
	if _, err := db.Table("web_sources").WhereEq("id", src.ID).Update(ctx, db.Values{"served_at": at}); err != nil {
		slog.WarnContext(ctx, "web feed: mark served", "id", src.ID, "err", err)
	}
}

func renderRSS(src models.WebSource, rows []models.WebSourceItem) ([]byte, time.Time, error) {
	lastModified := src.CreatedAt.UTC().Truncate(time.Second)
	doc := rssDoc{Version: "2.0", Channel: rssChannel{
		Title:       src.Title,
		Link:        src.SiteURL,
		Description: "Posts from " + src.ListingURL + ", collected by Morgenblau",
		Items:       []rssItem{},
	}}
	for _, r := range rows {
		if seen := r.FirstSeenAt.UTC().Truncate(time.Second); seen.After(lastModified) {
			lastModified = seen
		}
		it := feedItem(r)
		item := rssItem{Title: it.Title, Link: it.URL, GUID: rssGUID{IsPermaLink: "true", Value: it.URL}, Description: it.Excerpt}
		if !it.Date.IsZero() {
			item.PubDate = it.Date.UTC().Format(time.RFC1123Z)
		}
		doc.Channel.Items = append(doc.Channel.Items, item)
	}
	body, err := xml.Marshal(doc)
	if err != nil {
		return nil, time.Time{}, err
	}
	return append([]byte(xml.Header), body...), lastModified, nil
}

func notModified(r *http.Request, etag string, lastModified time.Time) bool {
	if inm := r.Header.Get("If-None-Match"); inm != "" {
		for tag := range strings.SplitSeq(inm, ",") {
			tag = strings.TrimPrefix(strings.TrimSpace(tag), "W/")
			if tag == "*" || tag == etag {
				return true
			}
		}
		return false
	}
	since, err := http.ParseTime(r.Header.Get("If-Modified-Since"))
	return err == nil && !lastModified.Truncate(time.Second).After(since)
}
