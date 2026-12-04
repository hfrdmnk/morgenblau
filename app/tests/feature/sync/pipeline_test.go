package sync_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/fetcher"
	"app/models"
	"app/safehttp"
	"app/syncengine"
	"app/tests"
)

var pipelineNow = time.Date(2026, 5, 17, 10, 0, 0, 0, time.UTC)

type faviconCalls struct {
	sites []string
	icon  string
}

func (f *faviconCalls) discover(_ context.Context, site string) (string, error) {
	f.sites = append(f.sites, site)
	return f.icon, nil
}

func pipelineFor(servers ...*feedServer) syncengine.Pipeline {
	ports := make([]int, 0, len(servers))
	for _, s := range servers {
		ports = append(ports, s.port())
	}
	return syncengine.Pipeline{
		Fetcher:       fetcher.New(fetcher.WithSafeHTTPOptions(safehttp.WithAllowLoopbackPorts(ports...))),
		Favicon:       (&faviconCalls{}).discover,
		YouTubeHandle: func(context.Context, string) (string, error) { return "", nil },
		YouTubeGone:   func(context.Context, string) (bool, error) { return false, nil },
	}
}

func catalogFeed(client *laraveltest.Client, feedURL string, states ...func(*models.Feed)) models.Feed {
	return client.Create(factories.Feed, append([]func(*models.Feed){func(f *models.Feed) { f.FeedURL, f.SiteURL, f.Title = feedURL, nil, nil }}, states...)...)
}

func feedAt(t *testing.T, ctx context.Context, feedURL string) models.Feed {
	t.Helper()
	feed, err := model.Query[models.Feed]().WhereEq("feed_url", feedURL).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return feed
}

func entryOf(t *testing.T, ctx context.Context, feedURL, guid string) models.FeedEntry {
	t.Helper()
	entry, err := model.Query[models.FeedEntry]().WhereEq("slug", syncengine.EntrySlug(feedURL, guid)).First(ctx)
	if err != nil {
		t.Fatalf("entry %s: %v", guid, err)
	}
	return entry
}

func publishedAt(t *testing.T, ctx context.Context, feedURL, guid string) string {
	t.Helper()
	entry := entryOf(t, ctx, feedURL, guid)
	if entry.PublishedAt == nil {
		return ""
	}
	return entry.PublishedAt.UTC().Format(time.RFC3339)
}

func stamp(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func TestAFetchStoresTheFeedItsEntriesAndItsIcon(t *testing.T) {
	client := tests.New(t).TravelTo(pipelineNow)
	feed := newFeedServer(t, rss(`<item>
<title>Video item</title>
<link>https://site.example.com/video</link>
<guid>guid-video</guid>
<description><![CDATA[<p>Hello <strong>reader</strong></p><script>alert("x")</script>]]></description>
<enclosure url="https://site.example.com/video.mp4" type="video/mp4" />
</item>
<item>
<title><![CDATA[ It&#x27;s a Q&amp;A ]]></title>
<link>https://site.example.com/post</link>
<guid>guid-post</guid>
<description><![CDATA[<p>Plain post</p>]]></description>
</item>`))
	feedURL := feed.URL + "/feed.xml"
	favicons := &faviconCalls{icon: "https://site.example.com/favicon.ico"}
	p := pipelineFor(feed)
	p.Favicon = favicons.discover

	if err := p.Fetch(client.Context(), feedURL); err != nil {
		t.Fatal(err)
	}

	ctx := client.Context()
	stored := feedAt(t, ctx, feedURL)
	if deref(stored.SiteURL) != "https://site.example.com/" || stored.Title != nil {
		t.Errorf("feed site = %q, title = %v: a refresh never writes the feed's own title, so it cannot clobber the title a reader chose", deref(stored.SiteURL), stored.Title)
	}
	if deref(stored.IconURL) != "https://site.example.com/favicon.ico" || len(favicons.sites) != 1 || favicons.sites[0] != "https://site.example.com/" {
		t.Errorf("icon = %q, favicon lookups = %v", deref(stored.IconURL), favicons.sites)
	}
	if stamp(stored.LastFetchedAt) != pipelineNow.Format(time.RFC3339) {
		t.Errorf("last_fetched_at = %s", stamp(stored.LastFetchedAt))
	}
	video, post := entryOf(t, ctx, feedURL, "guid-video"), entryOf(t, ctx, feedURL, "guid-post")
	if video.ContentType != "video" || post.ContentType != "blogpost" {
		t.Errorf("content types = %s, %s", video.ContentType, post.ContentType)
	}
	if deref(post.Title) != "It's a Q&A" {
		t.Errorf("title = %q: Ghost and other generators put entity-escaped text inside CDATA, which gofeed returns verbatim", deref(post.Title))
	}
	if body := deref(video.ContentHTML); body == "" || strings.Contains(body, "<script") {
		t.Errorf("body was not sanitized: %q", body)
	}
	if video.Metadata == nil || video.Metadata.V["enclosure"] == nil {
		t.Errorf("metadata = %+v, want the enclosure", video.Metadata)
	}
}

func TestAFeedWithoutALinkLooksUpTheFaviconOfItsOrigin(t *testing.T) {
	client := tests.New(t).TravelTo(pipelineNow)
	feed := newFeedServer(t, `<rss version="2.0"><channel><title>Example Publication</title><item><title>Post</title><link>https://example.com/post</link></item></channel></rss>`)
	favicons := &faviconCalls{}
	p := pipelineFor(feed)
	p.Favicon = favicons.discover

	if err := p.Fetch(client.Context(), feed.URL+"/feed.xml"); err != nil {
		t.Fatal(err)
	}
	if len(favicons.sites) != 1 || favicons.sites[0] != feed.URL {
		t.Errorf("favicon lookups = %v, want %s", favicons.sites, feed.URL)
	}
}

func TestAFreshIconIsNotLookedUpAgain(t *testing.T) {
	client := tests.New(t).TravelTo(pipelineNow)
	feed := newFeedServer(t, rss(`<item><title>Post</title><link>https://site.example.com/post</link></item>`))
	icon, fetchedAt := "https://site.example.com/favicon.ico", pipelineNow.Add(-time.Hour)
	catalogFeed(client, feed.URL+"/feed.xml", func(f *models.Feed) { f.IconURL, f.IconFetchedAt = &icon, &fetchedAt })
	favicons := &faviconCalls{icon: "https://site.example.com/new.ico"}
	p := pipelineFor(feed)
	p.Favicon = favicons.discover

	if err := p.Fetch(client.Context(), feed.URL+"/feed.xml"); err != nil {
		t.Fatal(err)
	}
	if len(favicons.sites) != 0 || deref(feedAt(t, client.Context(), feed.URL+"/feed.xml").IconURL) != icon {
		t.Errorf("favicon lookups = %v, want none and the stored icon kept", favicons.sites)
	}
}

func TestANotModifiedFeedOnlyRecordsTheFetch(t *testing.T) {
	client := tests.New(t).TravelTo(pipelineNow)
	feed := newFeedServer(t, rss(`<item><title>First</title><link>https://site.example.com/first</link></item>`))
	feed.etag = `"v1"`
	feedURL := feed.URL + "/feed.xml"
	p := pipelineFor(feed)
	if err := p.Fetch(client.Context(), feedURL); err != nil {
		t.Fatal(err)
	}
	feed.serve(http.StatusOK, rss(`<item><title>Second</title><link>https://site.example.com/second</link></item>`))

	client.Travel(time.Hour)
	if err := p.Fetch(client.Context(), feedURL); err != nil {
		t.Fatal(err)
	}

	stored := feedAt(t, client.Context(), feedURL)
	if deref(stored.Etag) != `"v1"` || stamp(stored.LastFetchedAt) != pipelineNow.Add(time.Hour).Format(time.RFC3339) || stored.ConsecutiveFailures != 0 {
		t.Errorf("feed = etag %q, fetched %s, failures %d", deref(stored.Etag), stamp(stored.LastFetchedAt), stored.ConsecutiveFailures)
	}
	client.AssertDatabaseMissing("feed_entries", db.Values{"guid": "https://site.example.com/second"})
}

func TestAFailedFetchClimbsTheBackoffLadder(t *testing.T) {
	for name, tc := range map[string]struct {
		prior      int64
		retryAfter string
		status     int
		want       time.Duration
	}{
		"first failure":                       {0, "", http.StatusInternalServerError, 5 * time.Minute},
		"third failure":                       {2, "", http.StatusInternalServerError, time.Hour},
		"Retry-After beats the ladder":        {0, "7200", http.StatusTooManyRequests, 2 * time.Hour},
		"Retry-After is clamped to the cap":   {0, "999999", http.StatusTooManyRequests, 24 * time.Hour},
		"the ladder beats a short RetryAfter": {3, "30", http.StatusTooManyRequests, 6 * time.Hour},
	} {
		t.Run(name, func(t *testing.T) {
			client := tests.New(t).TravelTo(pipelineNow)
			feed := newFeedServer(t, "")
			feed.retryAfter = tc.retryAfter
			feed.serve(tc.status, "")
			feedURL := feed.URL + "/feed.xml"
			catalogFeed(client, feedURL, func(f *models.Feed) { f.ConsecutiveFailures = tc.prior })

			if err := pipelineFor(feed).Fetch(client.Context(), feedURL); err == nil {
				t.Fatal("want the fetch error")
			}

			stored := feedAt(t, client.Context(), feedURL)
			if stored.ConsecutiveFailures != tc.prior+1 || stamp(stored.NextFetchAt) != pipelineNow.Add(tc.want).Format(time.RFC3339) {
				t.Errorf("failures = %d, next fetch = %s; want %d, %s", stored.ConsecutiveFailures, stamp(stored.NextFetchAt), tc.prior+1, pipelineNow.Add(tc.want).Format(time.RFC3339))
			}
			if stored.LastFetchedAt != nil {
				t.Errorf("last_fetched_at = %s, want unset after a failure", stamp(stored.LastFetchedAt))
			}
		})
	}
}

func TestABackedOffFeedIsSkippedUntilItsNextFetchThenRecovers(t *testing.T) {
	client := tests.New(t).TravelTo(pipelineNow)
	feed := newFeedServer(t, "")
	feed.serve(http.StatusInternalServerError, "")
	feedURL := feed.URL + "/feed.xml"
	catalogFeed(client, feedURL)
	p := pipelineFor(feed)

	if err := p.Fetch(client.Context(), feedURL); err == nil {
		t.Fatal("want the scripted 500")
	}
	feed.serve(http.StatusOK, rss(`<item><title>Recovered</title><link>https://site.example.com/recovered</link><guid>guid-recovered</guid></item>`))
	if err := p.Fetch(client.Context(), feedURL); err != nil {
		t.Fatalf("a fetch in backoff = %v, want a silent skip", err)
	}
	if feed.requests() != 1 {
		t.Fatalf("requests = %d, want 1: a feed in backoff makes no request", feed.requests())
	}

	client.Travel(10 * time.Minute)
	if err := p.Fetch(client.Context(), feedURL); err != nil {
		t.Fatal(err)
	}
	stored := feedAt(t, client.Context(), feedURL)
	if feed.requests() != 2 || stored.ConsecutiveFailures != 0 || stored.NextFetchAt != nil {
		t.Errorf("requests = %d, failures = %d, next fetch = %s; want a recovered feed", feed.requests(), stored.ConsecutiveFailures, stamp(stored.NextFetchAt))
	}
	entryOf(t, client.Context(), feedURL, "guid-recovered")
}

func TestACancelledFetchRecordsNoFailure(t *testing.T) {
	client := tests.New(t).TravelTo(pipelineNow)
	feed := newFeedServer(t, rss(""))
	feedURL := feed.URL + "/feed.xml"
	catalogFeed(client, feedURL)
	ctx, cancel := context.WithCancel(client.Context())
	cancel()

	if err := pipelineFor(feed).Fetch(ctx, feedURL); err == nil {
		t.Fatal("want an error for a cancelled context")
	}
	if got := feedAt(t, client.Context(), feedURL).ConsecutiveFailures; got != 0 {
		t.Errorf("failures = %d, want 0: the caller gave up, which says nothing about the feed's health", got)
	}
}

func TestAnUnreachableFeedRecordsAFailure(t *testing.T) {
	client := tests.New(t).TravelTo(pipelineNow)
	feed := newFeedServer(t, "")
	feedURL := feed.URL + "/feed.xml"
	catalogFeed(client, feedURL)
	p := pipelineFor(feed)
	feed.Close()

	if err := p.Fetch(client.Context(), feedURL); err == nil {
		t.Fatal("want an error for an unreachable server")
	}
	if got := feedAt(t, client.Context(), feedURL).ConsecutiveFailures; got != 1 {
		t.Errorf("failures = %d, want 1", got)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAFailingYouTubeFeedRetriesOnTheNextSweep(t *testing.T) {
	const (
		feedURL = "https://www.youtube.com/feeds/videos.xml?channel_id=UCabcdefghijklmnopqrstuv"
		channel = "https://www.youtube.com/channel/UCabcdefghijklmnopqrstuv"
	)
	earlier := pipelineNow.Add(-24 * time.Hour)
	const (
		alone = iota
		outage
		longFailing
	)
	for name, tc := range map[string]struct {
		lone       int64
		goneAt     *time.Time
		others     int
		pageGone   bool
		wantLone   int64
		wantGone   *time.Time
		wantChecks int
		wantNext   time.Duration
	}{
		"during an outage, though six failures would wait a day on the ladder": {1, nil, outage, false, 1, nil, 0, 15 * time.Minute},
		"first lone failure":                           {0, nil, alone, true, 1, nil, 0, 15 * time.Minute},
		"second lone failure, channel there":           {1, nil, alone, false, 2, nil, 1, 15 * time.Minute},
		"second lone failure, channel gone":            {1, nil, alone, true, 2, &pipelineNow, 1, 24 * time.Hour},
		"between checks":                               {2, nil, alone, true, 3, nil, 0, 15 * time.Minute},
		"a day of lone failures mutes":                 {47, nil, alone, false, 48, nil, 1, 24 * time.Hour},
		"gone and still gone":                          {3, &earlier, alone, true, 4, &earlier, 1, 24 * time.Hour},
		"gone, but the channel is back":                {3, &earlier, alone, false, 4, nil, 1, 15 * time.Minute},
		"gone, during an outage":                       {3, &earlier, outage, false, 3, &earlier, 0, 24 * time.Hour},
		"feeds failing since before the outage window": {0, nil, longFailing, false, 1, nil, 0, 15 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			client := tests.New(t).TravelTo(pipelineNow)
			catalogFeed(client, feedURL, func(f *models.Feed) {
				f.ConsecutiveFailures, f.LoneFailures, f.ChannelGoneAt = 6, tc.lone, tc.goneAt
			})
			for i, suffix := range []string{"UCotherchannel000000001", "UCotherchannel000000002", "UCotherchannel000000003"} {
				catalogFeed(client, "https://www.youtube.com/feeds/videos.xml?channel_id="+suffix, func(f *models.Feed) {
					switch tc.others {
					case outage:
						f.ConsecutiveFailures, f.LastFetchedAt = int64(i+1), &pipelineNow
					case longFailing:
						since := pipelineNow.Add(-72 * time.Hour)
						f.ConsecutiveFailures, f.LastFetchedAt = 9, &since
					}
				})
			}
			var checked []string
			p := syncengine.Pipeline{
				Fetcher: fetcher.New(fetcher.WithTransport(roundTrip(func(*http.Request) (*http.Response, error) {
					return &http.Response{StatusCode: http.StatusInternalServerError, Body: http.NoBody, Header: http.Header{}}, nil
				}))),
				YouTubeGone: func(_ context.Context, page string) (bool, error) {
					checked = append(checked, page)
					return tc.pageGone, nil
				},
			}

			if err := p.Fetch(client.Context(), feedURL); err == nil {
				t.Fatal("want the 500")
			}

			got := feedAt(t, client.Context(), feedURL)
			if got.ConsecutiveFailures != 7 || got.LoneFailures != tc.wantLone || stamp(got.ChannelGoneAt) != stamp(tc.wantGone) {
				t.Errorf("failures = %d, lone = %d, gone = %q; want 7, %d, %q", got.ConsecutiveFailures, got.LoneFailures, stamp(got.ChannelGoneAt), tc.wantLone, stamp(tc.wantGone))
			}
			if want := pipelineNow.Add(tc.wantNext).Format(time.RFC3339); stamp(got.NextFetchAt) != want {
				t.Errorf("next fetch = %s, want %s: YouTube's feed server goes down for hours, so a live channel retries well inside the sweep instead of climbing a ladder that keeps landing it in the next outage", stamp(got.NextFetchAt), want)
			}
			if len(checked) != tc.wantChecks || (tc.wantChecks > 0 && checked[0] != channel) {
				t.Errorf("channel page checks = %v, want %d of %s: an outage's first failures read as lone before the rest are recorded, so the page is checked from the second lone failure, then on every failure while muted or gone", checked, tc.wantChecks, channel)
			}
		})
	}
}

func TestAYouTubeFeedStoresItsChannelsHandle(t *testing.T) {
	const channel = "https://www.youtube.com/channel/UCabcdefghijklmnopqrstuv"
	for name, tc := range map[string]struct {
		stored, handle string
		lookups        int
		want           string
	}{
		"handle already stored": {"https://www.youtube.com/@example", "https://www.youtube.com/@other", 0, "https://www.youtube.com/@example"},
		"channel page stored":   {channel, "https://www.youtube.com/@example", 1, "https://www.youtube.com/@example"},
		"bare origin stored":    {"https://www.youtube.com", "https://www.youtube.com/@example", 1, "https://www.youtube.com/@example"},
		"channel has no handle": {"https://www.youtube.com", "", 1, channel},
	} {
		t.Run(name, func(t *testing.T) {
			client := tests.New(t).TravelTo(pipelineNow)
			feed := newFeedServer(t, rssLinked(channel, ""))
			feedURL := feed.URL + "/feed.xml"
			catalogFeed(client, feedURL, func(f *models.Feed) { f.SiteURL = &tc.stored })
			var looked []string
			p := pipelineFor(feed)
			p.YouTubeHandle = func(_ context.Context, page string) (string, error) {
				looked = append(looked, page)
				return tc.handle, nil
			}

			if err := p.Fetch(client.Context(), feedURL); err != nil {
				t.Fatal(err)
			}

			if got := deref(feedAt(t, client.Context(), feedURL).SiteURL); got != tc.want {
				t.Errorf("site_url = %q, want %q: a channel's feeds link its /channel/ page at best, so its @handle page comes from that page, and a stored handle is kept", got, tc.want)
			}
			if len(looked) != tc.lookups || (tc.lookups > 0 && looked[0] != channel) {
				t.Errorf("handle lookups = %v, want %d of %s", looked, tc.lookups, channel)
			}
		})
	}
}

func TestABlogFeedLooksUpNoYouTubeHandle(t *testing.T) {
	client := tests.New(t).TravelTo(pipelineNow)
	feed := newFeedServer(t, rssLinked("https://blog.example.com/", ""))
	p := pipelineFor(feed)
	p.YouTubeHandle = func(context.Context, string) (string, error) {
		t.Error("looked up a YouTube handle for a blog feed")
		return "", nil
	}

	if err := p.Fetch(client.Context(), feed.URL+"/feed.xml"); err != nil {
		t.Fatal(err)
	}
	if got := deref(feedAt(t, client.Context(), feed.URL+"/feed.xml").SiteURL); got != "https://blog.example.com/" {
		t.Errorf("site_url = %q", got)
	}
}

func TestAPublicationDateIsRepairedButNeverMovesLater(t *testing.T) {
	client := tests.New(t).TravelTo(time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC))
	feed := newFeedServer(t, "")
	feedURL := feed.URL + "/feed.xml"
	catalogFeed(client, feedURL)
	p := pipelineFor(feed)
	check := func(published, updated, want string) {
		t.Helper()
		feed.serve(http.StatusOK, `<feed xmlns="http://www.w3.org/2005/Atom"><title>Example Publication</title><id>https://site.example.com/</id><entry><id>post</id><link href="https://site.example.com/post"/><published>`+published+`</published><updated>`+updated+`</updated></entry></feed>`)
		if err := p.Fetch(client.Context(), feedURL); err != nil {
			t.Fatal(err)
		}
		if got := publishedAt(t, client.Context(), feedURL, "post"); got != want {
			t.Errorf("published_at = %q, want %q", got, want)
		}
	}

	check("", "", "")
	client.Travel(24 * time.Hour)
	check("", "", "")
	check("", "2025-11-08  T08:00:00Z", "2025-11-08T08:00:00Z")
	check("", "not a date", "2025-11-08T08:00:00Z")
	check("", "2025-11-09T23:30:00-05:00", "2025-11-08T08:00:00Z")
	check("2025-11-07  T08:00:00Z", "2025-11-09T23:30:00-05:00", "2025-11-07T08:00:00Z")
}

func TestUndatedItemsFromTheFirstFetchStayUndated(t *testing.T) {
	client := tests.New(t).TravelTo(time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC))
	feed := newFeedServer(t, "")
	feedURL := feed.URL + "/feed.xml"
	catalogFeed(client, feedURL)
	p := pipelineFor(feed)
	items := `<item><title>About</title><link>https://site.example.com/about/</link><guid>https://site.example.com/about/</guid><pubDate>Mon, 01 Jan 0001 00:00:00 +0000</pubDate></item>` +
		`<item><title>Dated</title><link>https://site.example.com/dated</link><guid>https://site.example.com/dated</guid><pubDate>Thu, 01 Oct 2026 08:00:00 +0000</pubDate></item>`
	poll := func() {
		t.Helper()
		client.Travel(24 * time.Hour)
		if err := p.Fetch(client.Context(), feedURL); err != nil {
			t.Fatal(err)
		}
	}

	feed.serve(http.StatusInternalServerError, "")
	if err := p.Fetch(client.Context(), feedURL); err == nil {
		t.Fatal("want the scripted 500")
	}
	feed.serve(http.StatusOK, rss(items))
	poll()
	ctx := client.Context()
	if got := publishedAt(t, ctx, feedURL, "https://site.example.com/about/"); got != "" {
		t.Errorf("first fetch undated published_at = %q, want empty: undated items a feed carries when Morgenblau first fetches it are its back catalogue, not today's news", got)
	}
	if got := publishedAt(t, ctx, feedURL, "https://site.example.com/dated"); got != "2026-10-01T08:00:00Z" {
		t.Errorf("dated published_at = %q", got)
	}

	feed.serve(http.StatusOK, rss(`<item><title>Later</title><link>https://site.example.com/later</link><guid>https://site.example.com/later</guid></item>`+items))
	poll()
	if got := publishedAt(t, ctx, feedURL, "https://site.example.com/later"); got != "2026-10-12T12:00:00Z" {
		t.Errorf("later undated published_at = %q, want the first-seen time", got)
	}
	if got := publishedAt(t, ctx, feedURL, "https://site.example.com/about/"); got != "" {
		t.Errorf("history item published_at = %q after a later poll, want empty", got)
	}
}

func TestDateOnlyItemsTakeTheirFirstSeenTime(t *testing.T) {
	client := tests.New(t)
	feed := newFeedServer(t, "")
	feedURL := feed.URL + "/feed.xml"
	catalogFeed(client, feedURL)
	p := pipelineFor(feed)
	items := `<item><title>History</title><link>https://site.example.com/history</link><guid>history</guid><pubDate>Tue, 17 Nov 2026</pubDate></item>` +
		`<item><title>History ahead</title><link>https://site.example.com/ahead</link><guid>ahead</guid><pubDate>Wed, 18 Nov 2026</pubDate></item>` +
		`<item><title>Old</title><link>https://site.example.com/old</link><guid>old</guid><pubDate>Sun, 01 Nov 2026</pubDate></item>`
	want := map[string]string{
		"history": "2026-11-17T12:00:00Z",
		"ahead":   "2026-11-17T14:00:00Z",
		"old":     "2026-11-01T12:00:00Z",
	}
	poll := func(at time.Time, add string) {
		t.Helper()
		items += add
		feed.serve(http.StatusOK, rss(items))
		client.TravelTo(at)
		if err := p.Fetch(client.Context(), feedURL); err != nil {
			t.Fatal(err)
		}
		for guid, w := range want {
			if got := publishedAt(t, client.Context(), feedURL, guid); got != w {
				t.Errorf("%s published_at = %s, want %s", guid, got, w)
			}
		}
	}

	poll(time.Date(2026, 11, 17, 14, 0, 0, 0, time.UTC), "")
	want["today"], want["local"] = "2026-11-17T15:00:00Z", "2026-11-17T15:00:00Z"
	poll(time.Date(2026, 11, 17, 15, 0, 0, 0, time.UTC),
		`<item><title>Today</title><link>https://site.example.com/today</link><guid>today</guid><pubDate>Tue, 17 Nov 2026</pubDate></item>`+
			`<item><title>Local midnight</title><link>https://site.example.com/local</link><guid>local</guid><pubDate>Tue, 17 Nov 2026 00:00:00 +0100</pubDate></item>`)
	want["tomorrow"] = "2026-11-17T23:30:00Z"
	poll(time.Date(2026, 11, 17, 23, 30, 0, 0, time.UTC),
		`<item><title>Tomorrow in UTC</title><link>https://site.example.com/tomorrow</link><guid>tomorrow</guid><pubDate>Wed, 18 Nov 2026</pubDate></item>`)
	poll(time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC), "")
}

func TestOwnWebFeedUndatedItemsStayUndated(t *testing.T) {
	client := tests.New(t).TravelTo(time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC))
	feed := newFeedServer(t, "")
	plainURL, webURL := feed.URL+"/feed.xml", feed.URL+"/feed/abc"
	catalogFeed(client, plainURL)
	catalogFeed(client, webURL)
	p := pipelineFor(feed)
	p.UndatedHistory = func(feedURL string) bool { return feedURL == webURL }
	dated := `<item><title>Dated</title><link>https://site.example.com/dated</link><guid>https://site.example.com/dated</guid><pubDate>Thu, 01 Oct 2026 08:00:00 +0000</pubDate></item>`
	feed.serve(http.StatusOK, rss(dated))

	for i := range 3 {
		if i == 1 {
			feed.serve(http.StatusOK, rss(`<item><title>Undated</title><link>https://site.example.com/undated</link><guid>https://site.example.com/undated</guid></item>`+dated))
		}
		for _, feedURL := range []string{plainURL, webURL} {
			if err := p.Fetch(client.Context(), feedURL); err != nil {
				t.Fatal(err)
			}
		}
		client.Travel(24 * time.Hour)
		if i == 0 {
			continue
		}
		ctx := client.Context()
		if got := publishedAt(t, ctx, webURL, "https://site.example.com/undated"); got != "" {
			t.Errorf("web feed undated published_at = %q, want empty: generated feeds date every item a later poll finds, so an undated one is setup history and stays out of the digest", got)
		}
		if got := publishedAt(t, ctx, plainURL, "https://site.example.com/undated"); got != "2026-10-11T12:00:00Z" {
			t.Errorf("plain feed undated published_at = %q, want the first-seen time", got)
		}
		if got := publishedAt(t, ctx, webURL, "https://site.example.com/dated"); got != "2026-10-01T08:00:00Z" {
			t.Errorf("web feed dated published_at = %q", got)
		}
	}
}

func TestAnEntryThatFailsToStoreDoesNotLoseItsSiblings(t *testing.T) {
	client := tests.New(t).TravelTo(pipelineNow)
	feed := newFeedServer(t, rss(`<item><title>Bad</title><link>https://site.example.com/bad</link><guid>bad</guid></item>`+
		`<item><title>Good</title><link>https://site.example.com/good</link><guid>good</guid></item>`))
	feedURL := feed.URL + "/feed.xml"
	stored := catalogFeed(client, feedURL)
	client.Create(factories.FeedEntry.For("feed", &stored), func(e *models.FeedEntry) {
		e.GUID, e.Slug = "squatter", syncengine.EntrySlug(feedURL, "bad")
	})

	if err := pipelineFor(feed).Fetch(client.Context(), feedURL); err != nil {
		t.Fatalf("one entry's failed write failed the fetch: %v", err)
	}
	entryOf(t, client.Context(), feedURL, "good")
	if got := feedAt(t, client.Context(), feedURL); got.LastFetchedAt == nil {
		t.Error("a failed entry write rolled back the feed's fetch state")
	}
}
