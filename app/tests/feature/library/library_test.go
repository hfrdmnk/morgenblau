package library_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func library(t *testing.T, e env) []map[string]any {
	t.Helper()
	res := e.reader.Get("/library").AssertOK().AssertInertia("Library/Index").AssertHeader("Cache-Control", "private, no-store")
	return res.Prop[[]map[string]any]("saves.data")
}

func feedAt(e env, feedURL string, states ...func(*models.Feed)) models.Feed {
	return e.client.Create(factories.Feed, append([]func(*models.Feed){func(f *models.Feed) { f.FeedURL = feedURL }}, states...)...)
}

func entry(e env, feed models.Feed, slug, url, title string, published time.Time, states ...func(*models.FeedEntry)) models.FeedEntry {
	return e.client.Create(factories.FeedEntry.For("feed", feed), append([]func(*models.FeedEntry){func(entry *models.FeedEntry) {
		entry.Slug, entry.GUID, entry.URL, entry.Title, entry.PublishedAt, entry.ContentHTML = slug, slug, url, &title, &published, nil
	}}, states...)...)
}

func TestTheLibraryListsTheReadersSavesNewestFirstWithTheirCachedEntries(t *testing.T) {
	e := signIn(t)
	feed := feedAt(e, exampleFeed)
	seedSave(t, e, "3older", "https://blog.example.com/one", func(s *models.Save) {
		s.FeedURL, s.CreatedAt = new(exampleFeed), at("2026-06-01T00:00:00Z")
	})
	seedSave(t, e, "3newer", "https://blog.example.com/two", func(s *models.Save) { s.CreatedAt = at("2026-06-02T00:00:00Z") })
	e.client.Create(factories.Save, func(s *models.Save) {
		s.ItemURL, s.CreatedAt = "https://blog.example.com/one", at("2026-06-03T00:00:00Z")
	})
	entry(e, feed, "two", "https://blog.example.com/two", "The Second Post", at("2026-06-02T00:00:00Z"))

	saves := library(t, e)

	if len(saves) != 2 {
		t.Fatalf("saves = %v, want the reader's own two", saves)
	}
	newer, older := saves[0], saves[1]
	if newer["rkey"] != "3newer" || older["rkey"] != "3older" {
		t.Fatalf("order = %v, %v; want newest first", newer["rkey"], older["rkey"])
	}
	if newer["title"] != "The Second Post" || newer["entrySlug"] != "two" || newer["targetUrl"] != "https://blog.example.com/two" {
		t.Errorf("joined entry = %v", newer)
	}
	if newer["feedUrl"] != exampleFeed || newer["itemUrl"] != "https://blog.example.com/two" || newer["createdAt"] != "2026-06-02T00:00:00Z" {
		t.Errorf("save = %v, want the entry's feed as the fallback feed URL", newer)
	}
	for _, key := range []string{"title", "entrySlug", "targetUrl", "source", "minutes", "contentType", "tags", "cid"} {
		if _, ok := older[key]; ok {
			t.Errorf("uncached save has %s: %v", key, older)
		}
	}
	if older["feedUrl"] != exampleFeed || older["uri"] != "at://"+e.user.DID+"/blue.morgen.feed.save/3older" {
		t.Errorf("uncached save = %v, want its own feed URL and record URI", older)
	}
}

func TestASaveWhoseURLTwoFeedsCarryShowsOnceWithTheNewestEntry(t *testing.T) {
	e := signIn(t)
	seedSave(t, e, "3la", "https://blog.example.com/shared")
	entry(e, feedAt(e, "https://a.example.com/feed.xml"), "shared-old", "https://blog.example.com/shared", "Older Copy", at("2026-05-01T00:00:00Z"))
	entry(e, feedAt(e, "https://b.example.com/feed.xml"), "shared-new", "https://blog.example.com/shared", "Newer Copy", at("2026-05-09T00:00:00Z"))
	entry(e, feedAt(e, "https://c.example.com/feed.xml"), "shared-undated", "https://blog.example.com/shared", "Undated Copy", time.Time{}, func(entry *models.FeedEntry) { entry.PublishedAt = nil })

	saves := library(t, e)

	if len(saves) != 1 {
		t.Fatalf("saves = %v, want one row however many feeds carry the URL", saves)
	}
	if saves[0]["title"] != "Newer Copy" || saves[0]["entrySlug"] != "shared-new" {
		t.Errorf("entry = %v, want the newest dated entry", saves[0])
	}
}

func TestASaveWhoseURLTwoFeedsCarryPrefersTheEntryFromAFeedTheReaderFollows(t *testing.T) {
	e := signIn(t)
	seedSave(t, e, "3la", "https://blog.example.com/shared")
	followed := feedAt(e, "https://a.example.com/feed.xml")
	e.client.Create(factories.Subscription.For("user", e.user).For("feed", followed), func(s *models.Subscription) { s.Rkey = "sub-a" })
	entry(e, followed, "shared-followed", "https://blog.example.com/shared", "Followed Copy", at("2026-05-01T00:00:00Z"))
	entry(e, feedAt(e, "https://b.example.com/feed.xml"), "shared-other", "https://blog.example.com/shared", "Other Copy", at("2026-05-09T00:00:00Z"))

	saves := library(t, e)

	if len(saves) != 1 || saves[0]["entrySlug"] != "shared-followed" {
		t.Fatalf("saves = %v, want the entry from the followed feed", saves)
	}
	if source, _ := saves[0]["source"].(map[string]any); source["rkey"] != "sub-a" {
		t.Errorf("source = %v, want the reader's subscription", source)
	}
}

func TestASaveCarriesItsSourceAndReadingTime(t *testing.T) {
	e := signIn(t)
	feed := feedAt(e, exampleFeed, func(f *models.Feed) {
		f.SiteURL, f.Title, f.IconURL = new("https://blog.example.com"), new("Example Publication"), new("https://blog.example.com/icon.png")
	})
	e.client.Create(factories.Subscription.For("user", e.user).For("feed", feed), func(s *models.Subscription) {
		s.Rkey, s.Title = "sub-reader", new("The Reader's Name For It")
	})
	e.client.Create(factories.Subscription.For("feed", feed), func(s *models.Subscription) { s.Title = new("Someone Else's Name") })
	seedSave(t, e, "3article", "https://blog.example.com/article", func(s *models.Save) { s.CreatedAt = at("2026-06-01T00:00:00Z") })
	seedSave(t, e, "3video", "https://blog.example.com/video", func(s *models.Save) { s.CreatedAt = at("2026-06-02T00:00:00Z") })
	long := "<h2>First heading</h2><p>Second" + strings.Repeat(" <em>word</em>", 500) + "</p><script>var hidden = 1;</script>"
	entry(e, feed, "article", "https://blog.example.com/article", "An Article", at("2026-06-01T00:00:00Z"), func(entry *models.FeedEntry) {
		entry.ContentType, entry.ContentHTML, entry.ExtractedBody = "blogpost", new("<p>Only the teaser.</p>"), &long
	})
	entry(e, feed, "video", "https://blog.example.com/video", "A Video", at("2026-06-02T00:00:00Z"), func(entry *models.FeedEntry) {
		entry.ContentType, entry.ContentHTML = "video", new("<p>Short.</p>")
	})

	saves := library(t, e)

	if len(saves) != 2 {
		t.Fatalf("saves = %v", saves)
	}
	video, article := saves[0], saves[1]
	source, _ := article["source"].(map[string]any)
	want := map[string]any{
		"feedUrl": exampleFeed, "title": "The Reader's Name For It", "siteUrl": "https://blog.example.com",
		"faviconUrl": "https://blog.example.com/icon.png", "rkey": "sub-reader",
	}
	for key, value := range want {
		if source[key] != value {
			t.Errorf("source[%s] = %v, want %v", key, source[key], value)
		}
	}
	if article["minutes"] != float64(3) || article["contentType"] != "blogpost" {
		t.Errorf("article = %v, want 3 minutes of a blogpost", article)
	}
	if _, ok := video["minutes"]; ok || video["contentType"] != "video" {
		t.Errorf("video = %v, want no reading time", video)
	}
}

func TestASaveFromAFeedTheReaderDoesNotFollowUsesTheCatalogTitle(t *testing.T) {
	e := signIn(t)
	feed := feedAt(e, exampleFeed, func(f *models.Feed) { f.Title, f.IconURL = new("Example Publication"), nil })
	seedSave(t, e, "3la", examplePost)
	entry(e, feed, "post", examplePost, "A Post", at("2026-06-01T00:00:00Z"))

	source, _ := library(t, e)[0]["source"].(map[string]any)

	if source["title"] != "Example Publication" || source["faviconUrl"] != nil {
		t.Errorf("source = %v, want the catalog title and no favicon", source)
	}
	if _, ok := source["rkey"]; ok {
		t.Errorf("source = %v, want no subscription rkey", source)
	}
}

func TestAnEmptyLibraryIsAnEmptyList(t *testing.T) {
	e := signIn(t)

	e.reader.Get("/library").AssertOK().AssertInertia("Library/Index").AssertProp("saves.data", []any{}).AssertProp("saveCount", 0)
}

func TestNewsletterSavesMergeIntoTheLibraryByDateWithTheirReadingTime(t *testing.T) {
	e := signIn(t)
	seedSave(t, e, "3older", "https://blog.example.com/one", func(s *models.Save) { s.CreatedAt = at("2026-06-01T00:00:00Z") })
	seedSave(t, e, "3newest", "https://blog.example.com/two", func(s *models.Save) { s.CreatedAt = at("2026-06-03T00:00:00Z") })
	saveID := newsletterSave(t, e, "Issue 1", strings.Repeat("word ", 300), at("2026-06-02T00:00:00Z"), "letters")

	saves := library(t, e)

	if len(saves) != 3 || saves[0]["rkey"] != "3newest" || saves[2]["rkey"] != "3older" {
		t.Fatalf("saves = %v, want the newsletter save between the URL saves", saves)
	}
	letter := saves[1]
	source, _ := letter["source"].(map[string]any)
	if letter["kind"] != "newsletter" || letter["id"] != saveID || letter["title"] != "Issue 1" || letter["minutes"] != float64(2) || source["title"] != "Example Weekly" {
		t.Errorf("newsletter save = %v", letter)
	}
	if tags, _ := letter["tags"].([]any); len(tags) != 1 || tags[0] != "letters" {
		t.Errorf("tags = %v", letter["tags"])
	}
}

func TestTheLibraryLoadsItsSavesAPageAtATimeWithTheirReadingTime(t *testing.T) {
	e := signIn(t)
	feed := feedAt(e, exampleFeed)
	body := "<p>" + strings.Repeat("word ", 500) + "</p>"
	for i := range 45 {
		slug := fmt.Sprintf("post-%02d", i)
		url := "https://blog.example.com/" + slug
		seedSave(t, e, fmt.Sprintf("3s%02d", i), url, func(s *models.Save) { s.CreatedAt = at("2026-06-01T00:00:00Z").Add(time.Duration(i) * time.Hour) })
		entry(e, feed, slug, url, "Post "+slug, at("2026-06-01T00:00:00Z"), func(entry *models.FeedEntry) {
			entry.ContentType, entry.ContentHTML = "blogpost", &body
		})
	}

	first := e.reader.Get("/library?view=everything&sort=time").AssertOK().AssertProp("saveCount", 45).AssertProp("saves.total", 45)
	page := first.Prop[[]map[string]any]("saves.data")
	if len(page) != 40 || page[0]["rkey"] != "3s44" || page[39]["rkey"] != "3s05" || page[39]["minutes"] != float64(3) {
		t.Fatalf("first page = %d saves from %v to %v, want the 40 newest with their reading time", len(page), page[0]["rkey"], page[len(page)-1])
	}
	rest := e.reader.Get("/library?view=everything&sort=time&page=2").AssertOK().Prop[[]map[string]any]("saves.data")
	if len(rest) != 5 || rest[0]["rkey"] != "3s04" || rest[4]["rkey"] != "3s00" {
		t.Fatalf("second page = %v, want the 5 oldest", rest)
	}
}

func TestLibrarySearchAndSortRunAcrossEverySaveBeforePaging(t *testing.T) {
	e := signIn(t)
	feed := feedAt(e, exampleFeed)
	for i, title := range []string{"zebra crossings", "Árbol", "apples", "Grüße aus Zürich"} {
		slug := fmt.Sprintf("post-%d", i)
		url := "https://blog.example.com/" + slug
		seedSave(t, e, "3s"+slug, url, func(s *models.Save) {
			s.CreatedAt = at("2026-06-01T00:00:00Z").Add(time.Duration(i) * time.Hour)
			if i == 0 {
				s.Tags = db.NewJSON([]string{"Life  advice"})
			}
		})
		entry(e, feed, slug, url, title, at("2026-06-01T00:00:00Z"))
	}
	newsletterSave(t, e, "Apfelstrudel", "words", at("2026-06-09T00:00:00Z"), "life")

	titles := func(path string) []any {
		var out []any
		for _, save := range e.reader.Get(path).AssertOK().Prop[[]map[string]any]("saves.data") {
			out = append(out, save["title"])
		}
		return out
	}
	if got := titles("/library?view=everything"); !reflect.DeepEqual(got, []any{"Apfelstrudel", "apples", "Árbol", "Grüße aus Zürich", "zebra crossings"}) {
		t.Errorf("by title = %v, want case and accents ignored", got)
	}
	if got := titles("/library?view=everything&q=zurich+GRÜßE"); !reflect.DeepEqual(got, []any{"Grüße aus Zürich"}) {
		t.Errorf("search = %v", got)
	}
	if got := titles("/library?view=everything&q=%23life+advice"); !reflect.DeepEqual(got, []any{"zebra crossings"}) {
		t.Errorf("multi-word tag = %v, want the save tagged Life advice, not the one tagged life", got)
	}
	e.reader.Get("/library?view=everything&q=nothing+here").AssertOK().AssertProp("saves.total", 0).AssertProp("saveCount", 5)
}

func TestLibraryTagsComeMostUsedFirst(t *testing.T) {
	e := signIn(t)
	seedSave(t, e, "3a", "https://blog.example.com/a", func(s *models.Save) { s.Tags = db.NewJSON([]string{"zeta", "Design"}) })
	seedSave(t, e, "3b", "https://blog.example.com/b", func(s *models.Save) { s.Tags = db.NewJSON([]string{"design"}) })
	newsletterSave(t, e, "Issue 1", "words", at("2026-06-02T00:00:00Z"), "Alpha")

	e.reader.Get("/library").AssertOK().AssertProp("tags", []any{"Design", "Alpha", "zeta"})
}

func TestTheCommandMenuLooksUpTheSameSavesAsJSON(t *testing.T) {
	e := signIn(t)
	seedSave(t, e, "3la", examplePost)
	newsletterSave(t, e, "Issue 1", "words", at("2026-06-02T00:00:00Z"))

	res := e.reader.GetJSON("/saves").AssertOK().AssertHeader("Cache-Control", "private, no-store")

	saves := res.JSON[[]map[string]any]()
	if len(saves) != 2 || saves[0]["rkey"] != "3la" || saves[1]["kind"] != "newsletter" {
		t.Errorf("saves = %v, want the newer URL save then the newsletter save", saves)
	}
}

func TestSaveTagsMergeURLAndNewsletterSavesWithoutDuplicates(t *testing.T) {
	e := signIn(t)
	seedSave(t, e, "3a", "https://blog.example.com/a", func(s *models.Save) { s.Tags = db.NewJSON([]string{"Read-Later", "design"}) })
	seedSave(t, e, "3b", "https://blog.example.com/b", func(s *models.Save) { s.Tags = db.NewJSON([]string{"read-later", "Zeta"}) })
	seedSave(t, e, "3c", "https://blog.example.com/c")
	e.client.Create(factories.Save, func(s *models.Save) { s.Tags = db.NewJSON([]string{"someone-elses"}) })
	newsletterSave(t, e, "Issue 1", "words", at("2026-06-02T00:00:00Z"), "Letters", "DESIGN")

	e.reader.GetJSON("/saves/tags").AssertOK().
		AssertHeader("Cache-Control", "private, no-store").
		AssertExactJSON(map[string]any{"tags": []string{"design", "Letters", "Read-Later", "Zeta"}})
}

func TestSaveTagsWithNothingTaggedAreAnEmptyList(t *testing.T) {
	e := signIn(t)

	e.reader.GetJSON("/saves/tags").AssertOK().AssertExactJSON(map[string]any{"tags": []string{}})
}

func TestGuestsCannotOpenTheLibrary(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"APP_URL": "https://app.example.com"}))

	client.WithoutRedirects().Get("/library").AssertRedirect("/login")
	client.WithoutRedirects().GetJSON("/saves").AssertUnauthorized()
	client.WithoutRedirects().GetJSON("/saves/tags").AssertUnauthorized()
}
