package webfeeds_test

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mmcdole/gofeed"
	"go.laravel.com/laraveltest"

	"app/tests"
)

type feedClient struct {
	client *laraveltest.Client
	gen    *generator
}

func generatedFeed(t *testing.T) (feedClient, string) {
	t.Helper()
	client := newClient(t)
	client.TravelTo(testNow)
	gen := &generator{generated: exampleGenerated()}
	install(client, gen, 0)
	reader, _, _ := tests.SignIn(t, client)
	id := reader.From(page).Post("/web-sources", url.Values{"url": {"https://news.example.com/"}}).
		AssertOK().
		Flash[string]("generated.id")
	if id == "" {
		t.Fatal("no generated feed")
	}
	return feedClient{client: client.NewBrowser(), gen: gen}, id
}

func TestAnyoneCanReadAGeneratedFeedAtBothPaths(t *testing.T) {
	g, id := generatedFeed(t)

	for _, path := range []string{"/feed/", "/web/"} {
		res := g.client.Get(path+id).
			AssertOK().
			AssertHeader("Content-Type", "application/rss+xml; charset=utf-8").
			AssertHeaderPresent("ETag").
			AssertHeader("Last-Modified", "Sat, 10 Oct 2026 09:00:00 GMT").
			AssertCookieMissing("laravel_session")
		if res.Header.Get("Set-Cookie") != "" {
			t.Errorf("%s%s set a cookie %q; a public feed runs outside the session", path, id, res.Header.Get("Set-Cookie"))
		}
		feed, err := gofeed.NewParser().ParseString(res.Body)
		if err != nil || len(feed.Items) != 2 || feed.Title != "Example Publication" {
			t.Errorf("%s%s feed = %+v, %v", path, id, feed, err)
		}
		if !strings.HasPrefix(res.Body, `<?xml version="1.0" encoding="UTF-8"?>`+"\n"+`<rss version="2.0"><channel><title>Example Publication</title>`) {
			t.Errorf("%s%s body = %s", path, id, res.Body)
		}
	}
}

func TestOtherSitesMayReadAGeneratedFeedFromTheBrowser(t *testing.T) {
	g, id := generatedFeed(t)

	for _, path := range []string{"/feed/", "/web/"} {
		g.client.Get(path+id).
			AssertOK().
			AssertHeader("Access-Control-Allow-Origin", "*").
			AssertHeader("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS, PATCH").
			AssertHeader("Access-Control-Allow-Headers", "Accept, Authorization, Content-Type, X-CSRF-Token").
			AssertHeader("Access-Control-Allow-Credentials", "false")
	}
	g.client.Get("/feed/missing").AssertNotFound().AssertHeader("Access-Control-Allow-Origin", "*")
}

func TestAGeneratedFeedAnswersConditionalRequests(t *testing.T) {
	g, id := generatedFeed(t)

	etag := g.client.Get("/feed/" + id).AssertOK().Header.Get("ETag")
	g.client.WithHeader("If-None-Match", etag).Get("/feed/"+id).AssertNotModified().AssertHeader("ETag", etag)
	g.client.WithHeader("If-Modified-Since", "Sat, 10 Oct 2026 09:00:00 GMT").Get("/feed/" + id).AssertNotModified()
}

func TestUnknownFeedsAreThePlainGoNotFound(t *testing.T) {
	client := newClient(t)
	install(client, &generator{}, 0)

	for _, path := range []string{"/feed/missing", "/web/missing"} {
		res := client.Get(path).AssertNotFound()
		if res.Body != "404 page not found\n" {
			t.Errorf("%s body = %q, want net/http's not-found text as app/ answered", path, res.Body)
		}
	}
}

func TestReadingAFeedKeepsItsSourcePolled(t *testing.T) {
	g, id := generatedFeed(t)
	if src := storedSource(t, g.client, id); src.ServedAt != nil {
		t.Fatalf("served_at = %v before anyone read the feed", src.ServedAt)
	}

	g.client.Get("/feed/" + id).AssertOK()
	first := storedSource(t, g.client, id).ServedAt
	if first == nil || !first.Equal(testNow) {
		t.Fatalf("served_at = %v, want %v", first, testNow)
	}

	g.client.Travel(30 * time.Minute)
	g.client.Get("/web/" + id).AssertOK()
	if got := storedSource(t, g.client, id).ServedAt; !got.Equal(testNow) {
		t.Errorf("served_at = %v within the hour, want the first stamp kept", got)
	}

	g.client.Travel(31 * time.Minute)
	g.client.Get("/web/" + id).AssertOK()
	if got := storedSource(t, g.client, id).ServedAt; !got.Equal(testNow.Add(61 * time.Minute)) {
		t.Errorf("served_at = %v an hour later, want it restamped", got)
	}
}

func TestAFeedIsReadableWithoutTheGenerator(t *testing.T) {
	g, id := generatedFeed(t)
	install(g.client, nil, 0)

	g.client.Get("/feed/" + id).AssertOK().AssertSee("First post")
}

func TestAFeedAnswersHead(t *testing.T) {
	g, id := generatedFeed(t)

	g.client.Head("/feed/"+id).AssertOK().AssertHeader("Content-Type", "application/rss+xml; charset=utf-8")
}
