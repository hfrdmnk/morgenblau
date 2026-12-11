package sync_test

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/fetcher"
	"app/lexicon"
	"app/models"
	"app/pds"
	"app/syncengine"
	"app/tests"
)

const (
	httpFeedURL  = "http://blog.example.com/feed.xml"
	httpsFeedURL = "https://blog.example.com/feed.xml"
)

type schemeSite struct {
	mu     sync.Mutex
	pages  map[string]string
	status map[string]int
	hits   map[string]int
}

func newSchemeSite(pages map[string]string) *schemeSite {
	return &schemeSite{pages: pages, status: map[string]int{}, hits: map[string]int{}}
}

func (s *schemeSite) fetcher() *fetcher.Fetcher {
	return fetcher.New(fetcher.WithTransport(roundTrip(func(r *http.Request) (*http.Response, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		url := r.URL.String()
		s.hits[url]++
		body, ok := s.pages[url]
		status := http.StatusOK
		if code, set := s.status[url]; set {
			status = code
		} else if !ok {
			status = http.StatusNotFound
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
	})))
}

func (s *schemeSite) requests(url string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hits[url]
}

func TestAFetchOfAnHTTPFeedRecordsWhetherItsHTTPSURLServesTheFeed(t *testing.T) {
	feed := rss(`<item><title>Post</title><link>https://blog.example.com/post</link><guid>post</guid></item>`)
	for name, tc := range map[string]struct {
		httpsBody   string
		httpsStatus int
		want        bool
	}{
		"https serves the feed":           {feed, http.StatusOK, true},
		"https answers with a web page":   {`<html><body>Welcome</body></html>`, http.StatusOK, false},
		"https is missing":                {"", http.StatusNotFound, false},
		"https fails while http stays up": {"", http.StatusInternalServerError, false},
	} {
		t.Run(name, func(t *testing.T) {
			client := tests.New(t).TravelTo(pipelineNow)
			site := newSchemeSite(map[string]string{httpFeedURL: feed, httpsFeedURL: tc.httpsBody})
			site.status[httpsFeedURL] = tc.httpsStatus

			if err := (syncengine.Pipeline{Fetcher: site.fetcher(), Favicon: (&faviconCalls{}).discover}).Fetch(client.Context(), httpFeedURL); err != nil {
				t.Fatal(err)
			}

			got := feedAt(t, client.Context(), httpFeedURL)
			if got.ServesHTTPS != tc.want || stamp(got.HTTPSCheckedAt) != pipelineNow.Format(time.RFC3339) {
				t.Errorf("serves https = %v checked %q, want %v checked now", got.ServesHTTPS, stamp(got.HTTPSCheckedAt), tc.want)
			}
			entryOf(t, client.Context(), httpFeedURL, "post")
		})
	}
}

func TestTheHTTPSCheckRunsAtMostOnceAMonth(t *testing.T) {
	client := tests.New(t).TravelTo(pipelineNow)
	feed := rss(`<item><title>Post</title><link>https://blog.example.com/post</link></item>`)
	site := newSchemeSite(map[string]string{httpFeedURL: feed})
	p := syncengine.Pipeline{Fetcher: site.fetcher(), Favicon: (&faviconCalls{}).discover}

	for _, step := range []struct {
		travel time.Duration
		checks int
	}{{0, 1}, {29 * 24 * time.Hour, 1}, {2 * 24 * time.Hour, 2}} {
		client.Travel(step.travel)
		if err := p.Fetch(client.Context(), httpFeedURL); err != nil {
			t.Fatal(err)
		}
		if got := site.requests(httpsFeedURL); got != step.checks {
			t.Fatalf("https requests = %d, want %d", got, step.checks)
		}
	}
}

func TestAnHTTPSFeedOrAFailingHTTPFeedNeedsNoCheck(t *testing.T) {
	client := tests.New(t).TravelTo(pipelineNow)
	feed := rss(`<item><title>Post</title><link>https://blog.example.com/post</link></item>`)
	site := newSchemeSite(map[string]string{httpsFeedURL: feed})
	p := syncengine.Pipeline{Fetcher: site.fetcher(), Favicon: (&faviconCalls{}).discover}

	if err := p.Fetch(client.Context(), httpsFeedURL); err != nil {
		t.Fatal(err)
	}
	if got := site.requests(httpFeedURL); got != 0 {
		t.Errorf("http requests = %d, want none for a feed that is already https", got)
	}
	if got := feedAt(t, client.Context(), httpsFeedURL); got.HTTPSCheckedAt != nil {
		t.Errorf("https feed recorded a check at %s", stamp(got.HTTPSCheckedAt))
	}
}

func TestADeadHTTPFeedStillLearnsItsHTTPSURLWorks(t *testing.T) {
	client := tests.New(t).TravelTo(pipelineNow)
	catalogFeed(client, httpFeedURL)
	site := newSchemeSite(map[string]string{httpsFeedURL: rss(`<item><title>Post</title><link>https://blog.example.com/post</link></item>`)})
	site.status[httpFeedURL] = http.StatusGone

	if err := (syncengine.Pipeline{Fetcher: site.fetcher(), Favicon: (&faviconCalls{}).discover}).Fetch(client.Context(), httpFeedURL); err == nil {
		t.Fatal("want the 410")
	}
	got := feedAt(t, client.Context(), httpFeedURL)
	if !got.ServesHTTPS || got.ConsecutiveFailures != 1 {
		t.Errorf("serves https = %v, failures = %d; want true and 1", got.ServesHTTPS, got.ConsecutiveFailures)
	}
}

type upgradeFixture struct {
	client   *laraveltest.Client
	user     models.User
	pds      *tests.PDS
	httpFeed models.Feed
	opened   models.FeedEntry
	unopened models.FeedEntry
}

func followHTTPFeed(t *testing.T, servesHTTPS bool, prepare ...func(*tests.PDS)) upgradeFixture {
	t.Helper()
	client := tests.New(t).TravelTo(pipelineNow)
	_, user, pds := tests.SignIn(t, client)
	for _, p := range prepare {
		p(pds)
	}
	pds.Put(lexicon.Subscription, "3sub", rssRecord(httpFeedURL))
	save := saveRecord("https://blog.example.com/opened")
	save["feedUrl"] = httpFeedURL
	pds.Put(lexicon.Save, "3save", save)
	syncWith(t, client, user, syncengine.Engine{})

	f := upgradeFixture{client: client, user: user, pds: pds, httpFeed: feedAt(t, client.Context(), httpFeedURL)}
	if _, err := db.Table("feeds").WhereEq("id", f.httpFeed.ID).Update(client.Context(), db.Values{"serves_https": servesHTTPS, "https_checked_at": pipelineNow}); err != nil {
		t.Fatal(err)
	}
	body, earlier := "Extracted article body", pipelineNow.Add(-48*time.Hour)
	f.opened = client.Create(factories.FeedEntry.For("feed", &f.httpFeed), func(e *models.FeedEntry) {
		e.GUID, e.URL, e.Slug, e.ExtractedBody, e.PublishedAt = "opened", "https://blog.example.com/opened", syncengine.EntrySlug(httpFeedURL, "opened"), &body, &earlier
	})
	f.unopened = client.Create(factories.FeedEntry.For("feed", &f.httpFeed), func(e *models.FeedEntry) {
		e.GUID, e.URL, e.Slug = "unopened", "https://blog.example.com/unopened", syncengine.EntrySlug(httpFeedURL, "unopened")
	})
	client.Create(factories.EntryOpen, func(o *models.EntryOpen) { o.UserID, o.FeedEntryID = user.ID, &f.opened.ID })
	return f
}

func (f upgradeFixture) sync(t *testing.T, engine syncengine.Engine) []string {
	t.Helper()
	var mu sync.Mutex
	var fetched []string
	engine.Fetch = func(_ context.Context, url string) error {
		mu.Lock()
		defer mu.Unlock()
		fetched = append(fetched, url)
		return nil
	}
	if run := syncWith(t, f.client, f.user, engine); run.Status != models.SyncRunDone {
		t.Fatalf("sync status = %s, want done", run.Status)
	}
	return fetched
}

func recordFeedURL(record map[string]any) string {
	source, _ := record["source"].(map[string]any)
	url, _ := source["feedUrl"].(string)
	return url
}

func TestTheSyncMovesAReaderFromAnHTTPFeedToTheHTTPSFeedItServes(t *testing.T) {
	f := followHTTPFeed(t, true)
	commitsBefore := len(f.pds.Commits())

	fetched := f.sync(t, syncengine.Engine{})

	if got := recordFeedURL(f.pds.Records(lexicon.Subscription)["3sub"]); got != httpsFeedURL {
		t.Errorf("PDS subscription feedUrl = %q, want %q", got, httpsFeedURL)
	}
	if got, _ := f.pds.Records(lexicon.Save)["3save"]["feedUrl"].(string); got != httpsFeedURL {
		t.Errorf("PDS save feedUrl = %q, want %q", got, httpsFeedURL)
	}
	commits := f.pds.Commits()[commitsBefore:]
	if len(commits) != 1 || commits[0].Method != "com.atproto.repo.applyWrites" || len(commits[0].Writes) != 2 {
		t.Fatalf("commits = %+v, want one applyWrites that rewrites both records together", commits)
	}

	ctx := f.client.Context()
	httpsFeed := feedAt(t, ctx, httpsFeedURL)
	if sub := readerSubscriptions(t, ctx, f.user.ID)["3sub"]; sub.FeedID != httpsFeed.ID {
		t.Errorf("subscription follows feed %d, want the https feed %d", sub.FeedID, httpsFeed.ID)
	}
	if saves := readerSaves(t, ctx, f.user.ID); deref(saves["3save"].FeedURL) != httpsFeedURL {
		t.Errorf("save feed_url = %q, want %q", deref(saves["3save"].FeedURL), httpsFeedURL)
	}
	opened := entryOf(t, ctx, httpsFeedURL, "opened")
	if deref(opened.ExtractedBody) != "Extracted article body" || stamp(opened.PublishedAt) != stamp(f.opened.PublishedAt) || opened.URL != f.opened.URL {
		t.Errorf("copied entry = %+v, want the http entry's body, date and link", opened)
	}
	entryOf(t, ctx, httpsFeedURL, "unopened")
	f.client.AssertDatabaseHas("entry_opens", db.Values{"user_id": f.user.ID, "feed_entry_id": opened.ID})
	f.client.AssertDatabaseCount("entry_opens", 2)
	if !slices.Contains(fetched, httpsFeedURL) {
		t.Errorf("fetched = %v, want the https feed fetched in the same sync", fetched)
	}
}

func TestTheSyncMovesAPrivateReadersRecordsToTheHTTPSFeedInTheirSpace(t *testing.T) {
	f := followHTTPFeed(t, true, (*tests.PDS).KeepPrivate)
	commitsBefore := len(f.pds.Commits())

	f.sync(t, syncengine.Engine{})

	if got := recordFeedURL(f.pds.SpaceRecords(lexicon.Subscription)["3sub"]); got != httpsFeedURL {
		t.Errorf("space subscription feedUrl = %q, want %q", got, httpsFeedURL)
	}
	if got, _ := f.pds.SpaceRecords(lexicon.Save)["3save"]["feedUrl"].(string); got != httpsFeedURL {
		t.Errorf("space save feedUrl = %q, want %q", got, httpsFeedURL)
	}
	commits := f.pds.Commits()[commitsBefore:]
	if len(commits) != 1 || commits[0].Method != "com.atproto.space.applyWrites" || len(commits[0].Writes) != 2 {
		t.Fatalf("commits = %+v, want one space applyWrites that rewrites both records together", commits)
	}
	if len(f.pds.Records(lexicon.Subscription)) != 0 || len(f.pds.Records(lexicon.Save)) != 0 {
		t.Errorf("public repository = %v %v, want nothing", f.pds.Records(lexicon.Subscription), f.pds.Records(lexicon.Save))
	}
	if sub := readerSubscriptions(t, f.client.Context(), f.user.ID)["3sub"]; sub.FeedID != feedAt(t, f.client.Context(), httpsFeedURL).ID {
		t.Errorf("subscription follows feed %d, want the https feed", sub.FeedID)
	}
}

func TestAnHTTPOnlyFeedKeepsItsRecords(t *testing.T) {
	f := followHTTPFeed(t, false)
	commitsBefore := len(f.pds.Commits())

	f.sync(t, syncengine.Engine{})

	if commits := f.pds.Commits()[commitsBefore:]; len(commits) != 0 {
		t.Errorf("commits = %+v, want none", commits)
	}
	if got := recordFeedURL(f.pds.Records(lexicon.Subscription)["3sub"]); got != httpFeedURL {
		t.Errorf("PDS subscription feedUrl = %q, want it unchanged", got)
	}
	f.client.AssertDatabaseMissing("feeds", db.Values{"feed_url": httpsFeedURL})
}

func TestARecordChangedDuringTheUpgradeIsLeftForTheNextSync(t *testing.T) {
	for mode, prepare := range map[string]func(*tests.PDS){"public": func(*tests.PDS) {}, "private": (*tests.PDS).KeepPrivate} {
		t.Run(mode, func(t *testing.T) {
			f := followHTTPFeed(t, true, prepare)
			records := f.pds.Records
			repo := newHookedRepo()
			if mode == "private" {
				records, repo.Repo = f.pds.SpaceRecords, pds.ReaderRepo{Reader: &f.user}
			}
			repo.beforeList[lexicon.Save] = func(context.Context) {
				f.pds.Put(lexicon.Save, "3other", saveRecord("https://example.com/other"))
			}

			f.sync(t, syncengine.Engine{PDS: repo})

			if got := recordFeedURL(records(lexicon.Subscription)["3sub"]); got != httpFeedURL {
				t.Errorf("PDS subscription feedUrl = %q, want the write refused by the moved head", got)
			}
			ctx := f.client.Context()
			if sub := readerSubscriptions(t, ctx, f.user.ID)["3sub"]; sub.FeedID != f.httpFeed.ID {
				t.Errorf("subscription follows feed %d, want the http feed %d until the PDS takes the write", sub.FeedID, f.httpFeed.ID)
			}
			f.client.AssertDatabaseMissing("feeds", db.Values{"feed_url": httpsFeedURL})

			f.sync(t, syncengine.Engine{})

			if got := recordFeedURL(records(lexicon.Subscription)["3sub"]); got != httpsFeedURL {
				t.Errorf("PDS subscription feedUrl after the next sync = %q, want %q", got, httpsFeedURL)
			}
		})
	}
}

func TestAReaderWhoAlsoFollowsTheHTTPSFeedLosesTheHTTPDuplicate(t *testing.T) {
	f := followHTTPFeed(t, true)
	f.pds.Put(lexicon.Subscription, "3twin", rssRecord(httpsFeedURL))

	f.sync(t, syncengine.Engine{})

	records := f.pds.Records(lexicon.Subscription)
	if _, ok := records["3sub"]; ok || recordFeedURL(records["3twin"]) != httpsFeedURL {
		t.Errorf("PDS subscriptions = %v, want only the https twin", records)
	}
	subs := readerSubscriptions(t, f.client.Context(), f.user.ID)
	if len(subs) != 1 || feedURLOf(t, f.client.Context(), subs["3twin"].FeedID) != httpsFeedURL {
		t.Errorf("subscriptions = %+v, want only the https twin", subs)
	}
	entryOf(t, f.client.Context(), httpsFeedURL, "opened")
}
