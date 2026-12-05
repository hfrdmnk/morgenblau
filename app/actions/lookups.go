package actions

import (
	"cmp"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	readability "github.com/go-shiori/go-readability"
	"github.com/microcosm-cc/bluemonday"
	"go.laravel.com/date"
	"go.laravel.com/httpclient"

	"app/feedfinder"
	"app/fetcher"
	"app/safehttp"
	"app/services"
	"app/socialspec"
)

const (
	previewLimit   = 3
	profileTimeout = 6 * time.Second
	articleCap     = 5 << 20
	articleTimeout = 30 * time.Second
)

type Candidate struct {
	feedfinder.Candidate
	SubscribedVia *SubscribedVia `json:"subscribedVia,omitempty"`
}

type SubscribedVia struct {
	Kind  string `json:"kind"`
	Title string `json:"title,omitempty"`
}

type ExistingSubscription struct {
	FeedURL string  `json:"feedUrl"`
	Rkey    string  `json:"rkey"`
	Title   *string `json:"title"`
}

type Discovery struct {
	Candidates            []Candidate            `json:"candidates"`
	ExistingSubscriptions []ExistingSubscription `json:"existingSubscriptions"`
}

func Discover(ctx context.Context, userID int64, rawURL string) (Discovery, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return Discovery{}, invalid("url", "url is required")
	}
	cands, err := services.From(ctx).FeedFinder.Resolve(ctx, rawURL)
	if err != nil {
		slog.WarnContext(ctx, "discover sources: finder failed", "url", rawURL, "err", err)
		return Discovery{}, upstream("Couldn't reach that URL")
	}

	siblings := map[string][]SubscribedVia{}
	if subs, err := subscriptionsWithSiteURL(ctx, userID); err != nil {
		slog.WarnContext(ctx, "discover sources: sibling join failed", "err", err)
	} else {
		for _, s := range subs {
			key := sourceSiblingKey(s.Kind, s.FeedURL, deref(s.SiteURL))
			if key == "" {
				continue
			}
			title := cmp.Or(deref(s.Title), deref(s.CatalogTitle))
			siblings[key] = append(siblings[key], SubscribedVia{Kind: wireKind(s.Kind), Title: title})
		}
	}

	out := Discovery{Candidates: make([]Candidate, 0, len(cands)), ExistingSubscriptions: []ExistingSubscription{}}
	for _, c := range cands {
		probeKey := cmp.Or(c.Publication, c.FeedURL)
		row, err := findSubscription(ctx, userID, probeKey)
		if err != nil {
			slog.WarnContext(ctx, "discover sources: index probe failed", "err", err)
		} else if row != nil {
			out.ExistingSubscriptions = append(out.ExistingSubscriptions, ExistingSubscription{FeedURL: probeKey, Rkey: row.Rkey, Title: row.Title})
		}
		candidate := Candidate{Candidate: c}
		kind := wireKind(c.Kind)
		if key := sourceSiblingKey(kind, c.FeedURL, c.SiteURL); key != "" {
			for _, via := range siblings[key] {
				if via.Kind != kind {
					candidate.SubscribedVia = &via
					break
				}
			}
		}
		out.Candidates = append(out.Candidates, candidate)
	}
	return out, nil
}

type PreviewPost struct {
	Title       string `json:"title"`
	PublishedAt string `json:"publishedAt,omitempty"`
	URL         string `json:"url,omitempty"`
	ContentHTML string `json:"contentHtml,omitempty"`
}

func Preview(ctx context.Context, feedURL, publication string) ([]PreviewPost, error) {
	feedURL, publication = strings.TrimSpace(feedURL), strings.TrimSpace(publication)
	if (feedURL == "") == (publication == "") {
		return nil, invalid("feedUrl", "Send either feedUrl or publication")
	}
	posts, err := unsanitizedPreview(ctx, feedURL, publication)
	if err != nil {
		slog.WarnContext(ctx, "preview source: upstream failed", "feed", feedURL+publication, "err", err)
		if feedfinder.IsYouTubeFeedURL(feedURL) {
			down, healthErr := youtubeDown(ctx, date.Now(ctx).UTC())
			if healthErr != nil {
				slog.WarnContext(ctx, "preview source: youtube health failed", "err", healthErr)
			}
			if down {
				return nil, &Failure{Status: http.StatusBadGateway, Code: "youtube_down", Message: "YouTube's feeds are down right now"}
			}
		}
		return nil, upstream("Couldn't load recent posts")
	}
	slices.SortStableFunc(posts, func(a, b PreviewPost) int { return cmp.Compare(b.PublishedAt, a.PublishedAt) })
	posts = posts[:min(len(posts), previewLimit)]
	sanitizer := bluemonday.UGCPolicy()
	for i := range posts {
		posts[i].ContentHTML = sanitizer.Sanitize(posts[i].ContentHTML)
	}
	return posts, nil
}

func unsanitizedPreview(ctx context.Context, feedURL, publication string) ([]PreviewPost, error) {
	svc := services.From(ctx)
	posts := []PreviewPost{}
	if publication != "" {
		pub, err := svc.Publications.GetPublication(ctx, publication)
		if err != nil {
			return nil, err
		}
		docs, err := svc.Publications.ListDocuments(ctx, publication)
		if err != nil {
			return nil, err
		}
		for _, d := range docs {
			post := PreviewPost{Title: strings.TrimSpace(d.Title), PublishedAt: d.PublishedAt, ContentHTML: cmp.Or(d.Description, d.TextContent)}
			if d.Path != "" && pub.URL != "" {
				post.URL = pub.URL + "/" + strings.TrimPrefix(d.Path, "/")
			}
			posts = append(posts, post)
		}
		return posts, nil
	}
	res, err := svc.FeedFetcher.Fetch(ctx, feedURL, fetcher.FeedState{})
	if err != nil {
		return nil, err
	}
	if res.Feed == nil {
		return posts, nil
	}
	for _, it := range res.Feed.Items {
		post := PreviewPost{
			Title:       strings.TrimSpace(it.Title),
			URL:         it.Link,
			ContentHTML: cmp.Or(strings.TrimSpace(it.Content), strings.TrimSpace(it.Description)),
		}
		if at := cmp.Or(it.PublishedParsed, it.UpdatedParsed); at != nil {
			post.PublishedAt = at.UTC().Format(time.RFC3339)
		}
		posts = append(posts, post)
	}
	return posts, nil
}

func PreviewArticle(ctx context.Context, rawURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", invalid("url", "url must be a website address")
	}
	content, err := extractReadable(ctx, services.From(ctx).SafeHTTP(), u)
	if err != nil {
		slog.WarnContext(ctx, "preview article: extract failed", "url", u.String(), "err", err)
		return "", upstream("Couldn't load the article")
	}
	return content, nil
}

func extractReadable(ctx context.Context, client *httpclient.Client, u *url.URL) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, articleTimeout)
	defer cancel()
	resp, err := client.UserAgent(safehttp.UserAgent).Stream(ctx, http.MethodGet, u.String())
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", errors.New("upstream " + strconv.Itoa(resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, articleCap))
	if err != nil {
		return "", err
	}
	article, err := readability.FromReader(strings.NewReader(string(body)), u)
	if err != nil {
		return "", err
	}
	return bluemonday.UGCPolicy().Sanitize(article.Content), nil
}

type ProfileFollow struct {
	socialspec.Follow
	Rkey string `json:"rkey,omitempty"`
}

type SiteProfile struct {
	Name      string               `json:"name,omitempty"`
	Summary   string               `json:"summary,omitempty"`
	AboutHTML string               `json:"aboutHtml,omitempty"`
	Contact   []socialspec.Contact `json:"contact,omitempty"`
	Following []ProfileFollow      `json:"following,omitempty"`
}

func Profile(ctx context.Context, userID int64, rawURL string) (*SiteProfile, error) {
	origin, ok := webOrigin(rawURL)
	if !ok {
		return nil, invalid("url", "url must be a website address")
	}
	fetchCtx, cancel := context.WithTimeout(ctx, profileTimeout)
	defer cancel()
	profile, err := socialspec.Fetch(fetchCtx, services.From(ctx).SafeClient, origin)
	if err != nil || profile == nil {
		if err != nil {
			slog.WarnContext(ctx, "site profile: fetch failed", "origin", origin, "err", err)
		}
		return nil, nil
	}
	out := &SiteProfile{Name: profile.Name, Summary: profile.Summary, AboutHTML: profile.AboutHTML, Contact: profile.Contact}
	for _, f := range profile.Following {
		follow := ProfileFollow{Follow: f}
		if row, err := findSubscription(ctx, userID, f.FeedURL); err == nil && row != nil {
			follow.Rkey = row.Rkey
		}
		out.Following = append(out.Following, follow)
	}
	return out, nil
}

func webOrigin(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw != "" && !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", false
	}
	return u.Scheme + "://" + u.Host, true
}
