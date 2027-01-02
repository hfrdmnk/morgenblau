package reading_test

import (
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func entryOf(t *testing.T, reader *laraveltest.Client, slug string) map[string]any {
	t.Helper()
	res := reader.Get("/entry/"+slug).AssertProp("slug", slug)
	entry := deferred[any](t, res, "Entries/Show", "entry")
	if entry == nil {
		return nil
	}
	return entry.(map[string]any)
}

func TestTheReaderDefersAFollowedPostWithItsSourceAndSave(t *testing.T) {
	client, reader, user := signedIn(t)
	sub := follow(client, user, "notes", func(f *models.Feed) {
		f.Title, f.IconURL = new("Catalog Notes"), new("https://notes.example.com/icon.png")
	})
	entry := post(client, sub, "read-me", at("2026-07-10T08:00:00Z"), func(e *models.FeedEntry) {
		e.ContentHTML = new("<p>Summary</p>")
		e.Metadata = new(db.NewJSON(map[string]any{"author": "Example Author"}))
	})
	saved := client.Create(factories.Save.For(user, "user"), func(s *models.Save) {
		s.Rkey, s.ItemURL, s.Tags, s.CreatedAt = "3save", entry.URL, db.NewJSON([]string{"News"}), at("2026-07-10T09:00:00Z")
	})

	got := entryOf(t, reader, "read-me")

	if got["entrySlug"] != "read-me" || got["title"] != "Post read-me" || got["url"] != entry.URL || got["contentType"] != "blogpost" ||
		got["publishedAt"] != "2026-07-10T08:00:00Z" || got["body"] != "<p>Summary</p>" || got["metadata"] != `{"author":"Example Author"}` {
		t.Errorf("entry = %v", got)
	}
	source := got["source"].(map[string]any)
	if source["rkey"] != "notes" || source["title"] != "Catalog Notes" || source["feedUrl"] != "https://notes.example.com/feed.xml" ||
		source["siteUrl"] != "https://notes.example.com" || source["faviconUrl"] != "https://notes.example.com/icon.png" {
		t.Errorf("source = %v", source)
	}
	state := got["savedState"].(map[string]any)
	if state["rkey"] != saved.Rkey || state["savedAt"] != "2026-07-10T09:00:00Z" || len(state["tags"].([]any)) != 1 {
		t.Errorf("savedState = %v", state)
	}
}

func TestTheReaderPrefersTheExtractedArticleAndKeepsTheFeedText(t *testing.T) {
	client, reader, user := signedIn(t)
	post(client, follow(client, user, "notes", nil), "full", testNow, func(e *models.FeedEntry) {
		e.ContentHTML, e.ExtractedBody = new("<p>Summary</p>"), new("<p>The whole article</p>")
	})

	got := entryOf(t, reader, "full")
	if got["body"] != "<p>Summary</p>" {
		t.Errorf("body = %v, want the feed text so the reader can switch back", got["body"])
	}
	if article := got["article"].(map[string]any); article["body"] != "<p>The whole article</p>" || article["preferred"] != true {
		t.Errorf("article = %v, want the extraction, preferred", article)
	}
}

func TestAPostFromAFeedTheReaderDoesNotFollowIsUnavailable(t *testing.T) {
	client, reader, _ := signedIn(t)
	post(client, follow(client, client.Create(factories.User), "stranger", nil), "elsewhere", testNow)

	for _, slug := range []string{"elsewhere", "missing"} {
		if got := entryOf(t, reader, slug); got != nil {
			t.Errorf("%s: entry = %v, want null", slug, got)
		}
	}
}

func TestTheReaderOpensASavedPostFromAFeedTheReaderDoesNotFollow(t *testing.T) {
	client, reader, user := signedIn(t)
	entry := post(client, follow(client, client.Create(factories.User), "stranger", nil), "kept", testNow)
	client.Create(factories.Save.For(user, "user"), func(s *models.Save) { s.Rkey, s.ItemURL = "3kept", entry.URL })

	got := entryOf(t, reader, "kept")

	if got == nil || got["entrySlug"] != "kept" || got["url"] != entry.URL {
		t.Fatalf("entry = %v, want the saved post", got)
	}
	if source := got["source"].(map[string]any); source["rkey"] != "" || source["feedUrl"] != "https://stranger.example.com/feed.xml" {
		t.Errorf("source = %v, want the feed without a subscription", source)
	}
	if state := got["savedState"].(map[string]any); state["rkey"] != "3kept" {
		t.Errorf("savedState = %v", state)
	}
}

func TestTheReaderNamesTheBodyLinksThatArePostsOfTheSameFeed(t *testing.T) {
	client, reader, user := signedIn(t)
	sub := follow(client, user, "notes", nil)
	linkedAs := func(url string) func(*models.FeedEntry) { return func(e *models.FeedEntry) { e.URL = url } }
	post(client, sub, "second", testNow, linkedAs("https://notes.example.com/posts/second?utm_source=rss"))
	post(client, sub, "third", testNow)
	post(client, sub, "linked", testNow, linkedAs("https://elsewhere.example.net/story"))
	post(client, sub, "change-1", testNow, linkedAs("https://notes.example.com/changelog#1"))
	post(client, sub, "change-2", testNow, linkedAs("https://notes.example.com/changelog#2"))
	post(client, follow(client, user, "other", nil), "foreign", testNow)
	post(client, sub, "first", testNow, func(e *models.FeedEntry) {
		e.ContentHTML = new(`<p><a href="second">Relative</a> <a href="http://www.notes.example.com/posts/second/?a=1&amp;utm_medium=x">Another query</a>
			<a href="http://www.notes.example.com/posts/second/#part">Variant</a> <a href="/about">Not a post</a>
			<a href="https://notes.example.com/posts/first">Itself</a> <a href="/changelog#2">Shared page</a>
			<a href="https://elsewhere.example.net/story">Another site</a> <a href="https://other.example.com/posts/foreign">Another feed</a>
			<a href="mailto:writer@example.com">Mail</a></p>`)
		e.ExtractedBody = new(`<p><a href="https://notes.example.com/posts/third">Only in the article</a></p>`)
	})

	got := entryOf(t, reader, "first")["links"]

	want := map[string]any{
		"second": "second",
		"http://www.notes.example.com/posts/second/#part": "second",
		"https://notes.example.com/posts/third":           "third",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("links = %v, want %v", got, want)
	}
}

func TestASavedPostFromAnUnfollowedFeedLinksOnlyToPostsTheReaderCanOpen(t *testing.T) {
	client, reader, user := signedIn(t)
	sub := follow(client, client.Create(factories.User), "stranger", nil)
	also := post(client, sub, "also-kept", testNow)
	post(client, sub, "closed", testNow)
	kept := post(client, sub, "kept", testNow, func(e *models.FeedEntry) {
		e.ContentHTML = new(`<p><a href="/posts/also-kept">Saved</a> <a href="/posts/closed">Not saved</a></p>`)
	})
	for rkey, itemURL := range map[string]string{"3kept": kept.URL, "3also": also.URL} {
		client.Create(factories.Save.For(user, "user"), func(s *models.Save) { s.Rkey, s.ItemURL = rkey, itemURL })
	}

	got := entryOf(t, reader, "kept")["links"]

	if want := (map[string]any{"/posts/also-kept": "also-kept"}); !reflect.DeepEqual(got, want) {
		t.Errorf("links = %v, want %v", got, want)
	}
}

func TestTheReaderShowsANewsletterIssueOnlyToItsOwner(t *testing.T) {
	client, reader, user := signedIn(t)
	letters := newsletter(t, client, user, "Example Letters", models.NewsletterActive)
	message := issue(t, client, letters, "Weekly issue", testNow)

	got := entryOf(t, reader, message.Slug)

	if got["contentType"] != "newsletter" || got["title"] != "Weekly issue" || got["body"] != "<p>Weekly issue body</p>" {
		t.Errorf("entry = %v", got)
	}
	if meta := got["newsletter"].(map[string]any); meta["messageId"] != message.ID {
		t.Errorf("newsletter = %v", meta)
	}
	otherReader, _, _ := tests.SignIn(t, client)
	if got := entryOf(t, otherReader, message.Slug); got != nil {
		t.Errorf("another reader sees %v", got)
	}
}

func article(hits *atomic.Int64, status int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(status)
		w.Write([]byte(`<html><head><title>Article</title></head><body><nav>Menu</nav><article><h1>Article</h1>` +
			strings.Repeat(`<p>The whole article, paragraph after paragraph, long enough for readability to keep it.</p>`, 8) +
			`<script>alert(1)</script></article></body></html>`))
	}
}

func TestExtractingAnArticleStoresTheReadableBodyOnce(t *testing.T) {
	client, reader, user := signedIn(t)
	var hits atomic.Int64
	server := upstream(t, client, article(&hits, http.StatusOK))
	post(client, follow(client, user, "notes", nil), "partial", testNow, func(e *models.FeedEntry) {
		e.URL, e.ContentHTML = server.URL+"/posts/partial", new("<p>Summary</p>")
	})
	back := reader.WithoutRedirects().From("/entry/partial?from=2026-07-10")

	back.Post("/entry/partial/extract", nil).AssertRedirect("/entry/partial?from=2026-07-10")
	back.Post("/entry/partial/extract", nil).AssertRedirect("/entry/partial?from=2026-07-10")

	body := entryOf(t, reader, "partial")["article"].(map[string]any)["body"].(string)
	if !strings.Contains(body, "The whole article") || strings.Contains(body, "<script") || strings.Contains(body, "Menu") {
		t.Errorf("body = %q, want the sanitized article", body)
	}
	if hits.Load() != 1 {
		t.Errorf("upstream hits = %d, want 1: a stored extraction is served again", hits.Load())
	}
}

func TestExtractingRefusesWhatItCannotRead(t *testing.T) {
	client, reader, user := signedIn(t)
	var hits atomic.Int64
	server := upstream(t, client, article(&hits, http.StatusInternalServerError))
	sub := follow(client, user, "notes", nil)
	post(client, sub, "broken", testNow, func(e *models.FeedEntry) { e.URL = server.URL + "/posts/broken" })
	post(client, sub, "pathless", testNow, func(e *models.FeedEntry) { e.URL = "" })
	post(client, follow(client, client.Create(factories.User), "stranger", nil), "elsewhere", testNow, func(e *models.FeedEntry) {
		e.URL = server.URL + "/posts/elsewhere"
	})

	reader.WithoutRedirects().From("/entry/broken").Post("/entry/broken/extract", nil).AssertInvalid("article")
	reader.WithoutRedirects().From("/entry/pathless").Post("/entry/pathless/extract", nil).AssertRedirect("/entry/pathless")
	reader.Post("/entry/elsewhere/extract", nil).AssertNotFound()

	if hits.Load() != 1 {
		t.Errorf("upstream hits = %d, want only the followed post with a URL fetched", hits.Load())
	}
	if got := entryOf(t, reader, "broken")["body"]; got != nil {
		t.Errorf("body = %v after a failed extraction, want nothing stored", got)
	}
}
