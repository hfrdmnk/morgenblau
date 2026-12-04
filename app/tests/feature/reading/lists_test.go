package reading_test

import (
	"net/url"
	"slices"
	"testing"
	"time"

	"app/database/factories"
	"app/models"
)

func TestTheReaderStepsThroughTheFeedSourceItCameFrom(t *testing.T) {
	client, reader, user := signedIn(t)
	sub := follow(client, user, "3notes", nil)
	post(client, sub, "older", testNow.Add(-48*time.Hour))
	post(client, sub, "newer", testNow.Add(-time.Hour))
	post(client, follow(client, client.Create(factories.User), "3notes-elsewhere", nil), "theirs", testNow)

	res := reader.Get("/entries?from=" + url.QueryEscape("/sources/3notes")).AssertOK()

	if got := slugsOf(res.JSON[map[string]any]()["entries"]); !slices.Equal(got, []string{"newer", "older"}) {
		t.Errorf("entries = %v, want the source's posts newest first", got)
	}
	reader.Get("/entries?from=" + url.QueryEscape("/sources/3notes-elsewhere")).AssertNotFound()
}

func TestTheReaderStepsThroughTheNewsletterItCameFrom(t *testing.T) {
	client, reader, user := signedIn(t)
	letters := newsletter(t, client, user, "Example Letters", models.NewsletterActive)
	first := issue(t, client, letters, "First", testNow.Add(-48*time.Hour))
	second := issue(t, client, letters, "Second", testNow.Add(-time.Hour))
	theirs := newsletter(t, client, client.Create(factories.User), "Theirs", models.NewsletterActive)

	res := reader.Get("/entries?from=" + url.QueryEscape("/sources/newsletters/"+letters.ID)).AssertOK()

	if got := slugsOf(res.JSON[map[string]any]()["entries"]); !slices.Equal(got, []string{second.Slug, first.Slug}) {
		t.Errorf("entries = %v", got)
	}
	if got := res.Header.Get("Cache-Control"); got != "private, no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
	reader.Get("/entries?from=" + url.QueryEscape("/sources/newsletters/"+theirs.ID)).AssertNotFound()
}

func TestAListLookupCarriesOnlySlugs(t *testing.T) {
	client, reader, user := signedIn(t)
	post(client, follow(client, user, "notes", nil), "today", testNow.Add(-time.Hour), func(e *models.FeedEntry) { e.ContentHTML = new("<p>Body</p>") })

	entries := entriesOf(reader.Get("/entries?from=2026-07-10").AssertOK().JSON[map[string]any]()["entries"])

	if len(entries) != 1 || len(entries[0]) != 1 {
		t.Errorf("entries = %v, want only each post's slug", entries)
	}
}

func TestAListLookupForAnUnknownPlaceIsNotFound(t *testing.T) {
	_, reader, _ := signedIn(t)

	for _, from := range []string{"", "/library", "2026-02-30", "/sources/a/b"} {
		reader.Get("/entries?from=" + url.QueryEscape(from)).AssertNotFound()
	}
}
