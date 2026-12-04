package sources_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mmcdole/gofeed"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/feedfinder"
	"app/fetcher"
	"app/models"
	"app/safehttp"
	"app/services"
	"app/standardfeed"
)

type fakeFinder struct {
	candidates []feedfinder.Candidate
	err        error
}

func (f fakeFinder) Resolve(context.Context, string) ([]feedfinder.Candidate, error) {
	return f.candidates, f.err
}

type fakeFetcher struct {
	feed *gofeed.Feed
	err  error
	got  string
}

func (f *fakeFetcher) Fetch(_ context.Context, rawURL string, _ fetcher.FeedState) (*fetcher.Result, error) {
	f.got = rawURL
	return &fetcher.Result{Feed: f.feed}, f.err
}

type fakePublications struct {
	docs   []standardfeed.Document
	pubURL string
}

func (f fakePublications) GetPublication(_ context.Context, uri string) (*standardfeed.Publication, error) {
	return &standardfeed.Publication{URI: uri, URL: f.pubURL}, nil
}

func (f fakePublications) ListDocuments(context.Context, string) ([]standardfeed.Document, error) {
	return f.docs, nil
}

func query(path string, values map[string]string) string {
	q := url.Values{}
	for key, value := range values {
		q.Set(key, value)
	}
	return path + "?" + q.Encode()
}

func allowLoopback(client *laraveltest.Client, server *httptest.Server) {
	u, _ := url.Parse(server.URL)
	port, _ := strconv.Atoi(u.Port())
	services.From(client.Context()).SafeClient = safehttp.NewClient(10*time.Second, 5, safehttp.WithAllowLoopbackPorts(port))
}

func TestResolvingASiteListsItsCandidates(t *testing.T) {
	client, reader, _ := reading(t)
	services.From(client.Context()).FeedFinder = fakeFinder{candidates: []feedfinder.Candidate{{FeedURL: exampleFeed, Title: "Example"}}}

	reader.GetJSON(query("/sources/candidates", map[string]string{"url": "https://feeds.example.com"})).
		AssertOK().
		AssertJSONCount("candidates", 1).
		AssertJSONPath("candidates.0.feedUrl", exampleFeed).
		AssertJSONCount("existingSubscriptions", 0)
}

func TestResolvingFlagsSourcesAlreadyFollowed(t *testing.T) {
	cases := map[string]struct {
		followed  string
		candidate feedfinder.Candidate
	}{
		"feed":                                {exampleFeed, feedfinder.Candidate{FeedURL: exampleFeed}},
		"publication probed by its at-uri":    {publication, feedfinder.Candidate{Kind: "standardfeed", Publication: publication, SiteURL: "https://blog.example.com"}},
		"generated feed followed at its /web": {"https://app.example.com/web/abc", feedfinder.Candidate{FeedURL: "https://app.example.com/feed/abc"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			client, reader, user := reading(t)
			follows(client, user, "saved", func(f *models.Feed) { f.FeedURL = tc.followed })
			services.From(client.Context()).FeedFinder = fakeFinder{candidates: []feedfinder.Candidate{tc.candidate}}

			key := tc.candidate.FeedURL + tc.candidate.Publication
			reader.GetJSON(query("/sources/candidates", map[string]string{"url": "https://feeds.example.com"})).
				AssertOK().
				AssertJSONCount("existingSubscriptions", 1).
				AssertJSONPath("existingSubscriptions.0.feedUrl", key).
				AssertJSONPath("existingSubscriptions.0.rkey", "saved")
		})
	}
}

func TestResolvingFlagsTheOtherKindForTheSameSite(t *testing.T) {
	const site = "https://blog.example.com"
	const rssFeed = "https://blog.example.com/feed.xml"
	cases := []struct {
		name      string
		feed      func(*models.Feed)
		title     *string
		candidate feedfinder.Candidate
		wantKind  string
		wantTitle string
	}{
		{
			name:      "rss sub flags publication candidate",
			feed:      func(f *models.Feed) { f.FeedURL, f.SiteURL = rssFeed, new(site) },
			title:     new("My Blog"),
			candidate: feedfinder.Candidate{Kind: "standardfeed", Publication: publication, SiteURL: site},
			wantKind:  "rss", wantTitle: "My Blog",
		},
		{
			name: "standardfeed sub flags rss candidate with catalog title",
			feed: func(f *models.Feed) {
				f.FeedURL, f.Kind, f.SiteURL, f.Title = publication, "standardfeed", new(site), new("Pub Name")
			},
			candidate: feedfinder.Candidate{FeedURL: rssFeed, SiteURL: site},
			wantKind:  "standardfeed", wantTitle: "Pub Name",
		},
		{
			name:      "same kind same site not flagged",
			feed:      func(f *models.Feed) { f.FeedURL, f.SiteURL = rssFeed, new(site) },
			candidate: feedfinder.Candidate{FeedURL: "https://blog.example.com/comments.atom", SiteURL: site},
		},
		{
			name: "shared host different path not siblings",
			feed: func(f *models.Feed) {
				f.FeedURL, f.Kind, f.SiteURL = publication, "standardfeed", new("https://publishing.example.com/one")
			},
			candidate: feedfinder.Candidate{FeedURL: "https://publishing.example.com/two/feed.xml", SiteURL: "https://publishing.example.com/two"},
		},
		{
			name:      "www and trailing slash normalize equal",
			feed:      func(f *models.Feed) { f.FeedURL, f.SiteURL = rssFeed, new("https://www.blog.example.com/") },
			title:     new("My Blog"),
			candidate: feedfinder.Candidate{Kind: "standardfeed", Publication: publication, SiteURL: site},
			wantKind:  "rss", wantTitle: "My Blog",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, reader, user := reading(t)
			follows(client, user, "1", tc.feed, func(s *models.Subscription) { s.Title = tc.title })
			services.From(client.Context()).FeedFinder = fakeFinder{candidates: []feedfinder.Candidate{tc.candidate}}

			res := reader.GetJSON(query("/sources/candidates", map[string]string{"url": site})).AssertOK().AssertJSONCount("candidates", 1)

			if tc.wantKind == "" {
				res.AssertJSONMissingPath("candidates.0.subscribedVia")
				return
			}
			res.AssertJSONPath("candidates.0.subscribedVia.kind", tc.wantKind).AssertJSONPath("candidates.0.subscribedVia.title", tc.wantTitle)
		})
	}
}

func TestResolvingFailures(t *testing.T) {
	client, reader, _ := reading(t)
	services.From(client.Context()).FeedFinder = fakeFinder{err: errors.New("upstream down")}

	reader.GetJSON(query("/sources/candidates", map[string]string{"url": "https://feeds.example.com"})).AssertStatus(http.StatusBadGateway)
	reader.GetJSON(query("/sources/candidates", map[string]string{"url": "   "})).AssertBadRequest()
}

func day(d int) *time.Time {
	t := time.Date(2026, 10, d, 9, 0, 0, 0, time.UTC)
	return &t
}

func TestPreviewingAFeedShowsItsNewestThreeItemsSanitized(t *testing.T) {
	client, reader, _ := reading(t)
	feeds := &fakeFetcher{feed: &gofeed.Feed{Items: []*gofeed.Item{
		{Title: "Undated"},
		{Title: "Second", PublishedParsed: day(20), Link: "https://blog.example.com/second", Description: "Teaser", Content: `<p>Full <script>alert(1)</script>text</p>`},
		{Title: "Oldest", PublishedParsed: day(2)},
		{Title: "Newest", UpdatedParsed: day(27), Description: "<p>Only a summary</p>"},
		{Title: "Third", PublishedParsed: day(9)},
	}}}
	services.From(client.Context()).FeedFetcher = feeds

	reader.GetJSON(query("/sources/previews", map[string]string{"feedUrl": "https://blog.example.com/feed.xml"})).AssertOK().AssertExactJSON(map[string]any{"items": []any{
		map[string]any{"title": "Newest", "publishedAt": "2026-10-27T09:00:00Z", "contentHtml": "<p>Only a summary</p>"},
		map[string]any{"title": "Second", "publishedAt": "2026-10-20T09:00:00Z", "url": "https://blog.example.com/second", "contentHtml": "<p>Full text</p>"},
		map[string]any{"title": "Third", "publishedAt": "2026-10-09T09:00:00Z"},
	}})
	if feeds.got != "https://blog.example.com/feed.xml" {
		t.Errorf("fetched %q", feeds.got)
	}
}

func TestPreviewingAPublicationShowsItsNewestThreeDocuments(t *testing.T) {
	client, reader, _ := reading(t)
	services.From(client.Context()).Publications = fakePublications{pubURL: "https://publication.example.com", docs: []standardfeed.Document{
		{Title: "Old", PublishedAt: "2026-09-01T00:00:00Z", TextContent: "Plain body"},
		{Title: "New", PublishedAt: "2026-10-28T00:00:00Z", Path: "/posts/new", Description: "Summary", TextContent: "Ignored"},
		{Title: "Mid", PublishedAt: "2026-10-01T00:00:00Z"},
		{Title: "Older", PublishedAt: "2026-08-01T00:00:00Z"},
	}}

	reader.GetJSON(query("/sources/previews", map[string]string{"publication": publication})).AssertOK().
		AssertJSONPath("items.0.title", "New").
		AssertJSONPath("items.0.url", "https://publication.example.com/posts/new").
		AssertJSONPath("items.0.contentHtml", "Summary").
		AssertJSONPath("items.1.title", "Mid").
		AssertJSONPath("items.2.title", "Old").
		AssertJSONMissingPath("items.2.url").
		AssertJSONPath("items.2.contentHtml", "Plain body").
		AssertJSONCount("items", 3)
}

func TestPreviewingAnEmptyFeedIsAnEmptyList(t *testing.T) {
	client, reader, _ := reading(t)
	services.From(client.Context()).FeedFetcher = &fakeFetcher{feed: &gofeed.Feed{}}

	reader.GetJSON(query("/sources/previews", map[string]string{"feedUrl": "https://quiet.example.com/feed.xml"})).AssertOK().AssertExactJSON(map[string]any{"items": []any{}})
}

func TestPreviewRejections(t *testing.T) {
	client, reader, _ := reading(t)
	services.From(client.Context()).FeedFetcher = &fakeFetcher{err: errors.New("down")}

	reader.GetJSON("/sources/previews").AssertBadRequest()
	reader.GetJSON(query("/sources/previews", map[string]string{"feedUrl": "https://a.example.com/f", "publication": publication})).AssertBadRequest()
	reader.GetJSON(query("/sources/previews", map[string]string{"feedUrl": "https://down.example.com/feed.xml"})).AssertStatus(http.StatusBadGateway).AssertJSONPath("code", "upstream_error")
}

func TestAPreviewNamesTheYouTubeOutage(t *testing.T) {
	const youtubeFeed = "https://www.youtube.com/feeds/videos.xml?channel_id=UCexampleexampleexample1"
	for _, tc := range []struct {
		name   string
		outage bool
		feed   string
		code   string
	}{
		{"YouTube feed during an outage", true, youtubeFeed, "youtube_down"},
		{"other feed during an outage", true, "https://publication.example.com/feed.xml", "upstream_error"},
		{"YouTube feed without an outage", false, youtubeFeed, "upstream_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, reader, _ := reading(t)
			services.From(client.Context()).FeedFetcher = &fakeFetcher{err: errors.New("404 Not Found")}
			if tc.outage {
				now := client.Now()
				for i := range 5 {
					client.Create(factories.Feed, func(f *models.Feed) {
						f.FeedURL = "https://www.youtube.com/feeds/videos.xml?channel_id=UCexampleexampleexampl" + strconv.Itoa(10+i)
						f.ConsecutiveFailures, f.LastFetchedAt = 1, &now
					})
				}
			}

			reader.GetJSON(query("/sources/previews", map[string]string{"feedUrl": tc.feed})).AssertStatus(http.StatusBadGateway).AssertJSONPath("code", tc.code)
		})
	}
}

func TestPreviewingAnArticleExtractsItSanitized(t *testing.T) {
	client, reader, _ := reading(t)
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/posts/new" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>New</title></head><body><nav>Menu</nav><article><h1>New</h1>
<p>The first paragraph of the post is long enough for readability to keep it as the main content of this page.</p>
<p>A second paragraph carries on with more words, so the article clearly outweighs the navigation.<script>alert(1)</script></p>
</article></body></html>`))
	}))
	t.Cleanup(page.Close)
	allowLoopback(client, page)

	content := reader.GetJSON(query("/sources/previews/article", map[string]string{"url": page.URL + "/posts/new"})).AssertOK().JSON[map[string]string]()["contentHtml"]

	if !strings.Contains(content, "The first paragraph") || strings.Contains(content, "<script") {
		t.Errorf("contentHtml = %q, want the article without scripts", content)
	}
	reader.GetJSON(query("/sources/previews/article", map[string]string{"url": "ftp://files.example.com/a"})).AssertBadRequest()
	reader.GetJSON(query("/sources/previews/article", map[string]string{"url": page.URL + "/posts/missing"})).AssertStatus(http.StatusBadGateway)
}

func TestASiteProfileMarksFeedsTheReaderFollows(t *testing.T) {
	client, reader, user := reading(t)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/about.md":
			_, _ = w.Write([]byte("---\nsummary: Walks a lot.\n---\nHi.\n"))
		case "/.well-known/following.opml":
			_, _ = w.Write([]byte(`<opml version="2.0"><body><outline text="Avery" xmlUrl="https://avery.example.com/feed.xml"/><outline text="Example Publication" xmlUrl="https://publication.example.com/rss"/></body></opml>`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(site.Close)
	allowLoopback(client, site)
	follows(client, user, "avery-rkey", func(f *models.Feed) { f.FeedURL = "https://avery.example.com/feed.xml" })

	reader.GetJSON(query("/sources/profile", map[string]string{"url": site.URL + "/posts/1"})).AssertOK().
		AssertJSONPath("profile.summary", "Walks a lot.").
		AssertJSONCount("profile.following", 2).
		AssertJSONPath("profile.following.0.rkey", "avery-rkey").
		AssertJSONMissingPath("profile.following.1.rkey")
}

func TestASiteWithoutAProfileIsNull(t *testing.T) {
	client, reader, _ := reading(t)
	site := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(site.Close)
	allowLoopback(client, site)

	reader.GetJSON(query("/sources/profile", map[string]string{"url": site.URL})).AssertOK().AssertExactJSON(map[string]any{"profile": nil})
}

func TestAProfileNeedsAWebAddress(t *testing.T) {
	_, reader, _ := reading(t)

	for _, raw := range []string{"", "ftp://files.example.com", publication} {
		reader.GetJSON(query("/sources/profile", map[string]string{"url": raw})).AssertBadRequest()
	}
}
