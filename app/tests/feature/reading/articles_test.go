package reading_test

import (
	"strings"
	"testing"

	"app/models"
)

func prose(vocabulary string, words int) string {
	pool := strings.Fields(vocabulary)
	out := make([]string, words)
	for i := range out {
		out[i] = pool[(i*7+i/len(pool))%len(pool)]
	}
	return strings.Join(out, " ")
}

const articleVocabulary = "harbour lighthouse keeper winter storms ferry schedules village bakery morning fishermen nets " +
	"tides granite cliffs gulls lantern oil supply boat captain island school children letters mainland weather"

const summaryVocabulary = "essay reflection personal journey thoughts meaning notes perspective writing about why matters reader"

const chromeVocabulary = "home about contact newsletter subscribe archive previous entry next follow mastodon bluesky feed footer copyright"

const cookieVocabulary = "cookies consent partners advertising personalise accept reject manage preferences privacy " +
	"policy legitimate interest vendors storage device identifiers measurement audience insights"

func words(n int) string {
	return strings.Join(strings.Fields(prose(articleVocabulary, 900))[:n], " ")
}

func articleOf(t *testing.T, entry map[string]any) map[string]any {
	t.Helper()
	article, ok := entry["article"].(map[string]any)
	if !ok {
		t.Fatalf("article = %v, want an article choice for a blogpost with a web URL", entry["article"])
	}
	return article
}

func TestTheReaderChecksForTheFullArticleOnlyWhenTheFeedLooksPartial(t *testing.T) {
	client, reader, user := signedIn(t)
	sub := follow(client, user, "notes", nil)
	excerpt := words(300)
	cases := []struct {
		slug  string
		feed  string
		check bool
	}{
		{"empty-feed-body", "", true},
		{"short-post", "<p>" + words(120) + "</p>", true},
		{"long-full-post", "<p>" + words(400) + ".</p>", false},
		{"ellipsis", "<p>" + excerpt + "…</p>", true},
		{"bracketed-ellipsis", "<p>" + excerpt + " [...]</p>", true},
		{"continue-reading", "<p>" + excerpt + `</p><p><a href="https://notes.example.com/posts/continue-reading">Continue reading →</a></p>`, true},
		{"wordpress-footer", "<p>" + excerpt + `</p><p>The post <a href="https://notes.example.com/posts/wordpress-footer">Harbour</a> appeared first on <a href="https://notes.example.com">Example</a>.</p>`, true},
		{"ends-linking-the-post", "<p>" + excerpt + ` <a href="/posts/ends-linking-the-post/#more-12">More</a></p>`, true},
		{"ends-linking-elsewhere", "<p>" + excerpt + ` <a href="https://other.example.com/source">via</a></p>`, false},
	}
	for _, tc := range cases {
		post(client, sub, tc.slug, testNow, func(e *models.FeedEntry) { e.ContentHTML = new(tc.feed) })
	}
	for _, tc := range cases {
		t.Run(tc.slug, func(t *testing.T) {
			got := entryOf(t, reader, tc.slug)
			article := articleOf(t, got)
			if article["check"] != tc.check {
				t.Errorf("check = %v, want %v", article["check"], tc.check)
			}
			if article["preferred"] != false || article["body"] != nil {
				t.Errorf("article = %v, want no full body before extraction", article)
			}
		})
	}
}

func TestTheReaderPrefersTheExtractionOnlyWhenItIsTheFullerSamePost(t *testing.T) {
	client, reader, user := signedIn(t)
	sub := follow(client, user, "notes", nil)
	article := words(900)
	excerpt := "<p>" + words(150) + " […]</p>"
	cases := []struct {
		slug      string
		url       string
		feed      string
		extracted string
		preferred bool
	}{
		{"teaser-and-its-article", "", excerpt, "<p>" + article + "</p>", true},
		{"no-feed-text", "", "", "<p>" + words(40) + "</p>", true},
		{"feed-is-only-a-comments-link", "", `<a href="https://notes.example.com/posts/feed-is-only-a-comments-link">Comments</a>`, "<p>" + article + "</p>", true},
		{"cookie-wall-longer-than-the-teaser", "", excerpt, "<p>" + prose(cookieVocabulary, 600) + "</p>", false},
		{"full-feed-plus-page-chrome", "", "<p>" + words(600) + "</p>", "<p>" + words(700) + "</p>", false},
		{"paywall-stub-shorter-than-the-feed", "", excerpt, "<p>" + words(80) + " Subscribe to keep reading.</p>", false},
		{"custom-summary-sharing-a-third-of-its-words", "", "<p>" + words(12) + " " + prose(summaryVocabulary, 14) + ".</p>", "<p>" + article + "</p>", true},
		{"complete-post-inside-page-chrome", "", "<p>" + words(60) + ".</p>", "<p>" + prose(chromeVocabulary, 30) + "</p><p>" + words(60) + ".</p><p>" + prose(chromeVocabulary, 30) + "</p>", false},
		{"summary-the-article-closes-with", "", "<p>" + strings.Join(strings.Fields(article)[870:], " ") + "</p>", "<p>" + article + "</p>", true},
		{"comic-whose-page-drops-the-image", "", `<img src="/comics/dark-water.png" alt="Dark Water">`, "<p>" + prose(chromeVocabulary, 80) + "</p>", false},
		{"photo-whose-page-keeps-the-image", "", `<img src="/photos/ueno.jpg" alt="Ueno">`, `<p><img src="https://notes.example.com/photos/ueno.jpg" alt="Ueno"></p><p>Shot in Tokyo on a winter morning.</p>`, true},
		{"link-post-with-its-own-commentary", "https://other.example.org/article", "<p>" + words(60) + ".</p>", "<p>" + article + "</p>", false},
		{"post-on-a-subdomain-of-the-site", "https://blog.notes.example.com/post", excerpt, "<p>" + article + "</p>", true},
	}
	for _, tc := range cases {
		post(client, sub, tc.slug, testNow, func(e *models.FeedEntry) {
			if tc.url != "" {
				e.URL = tc.url
			}
			e.ContentHTML, e.ExtractedBody = new(tc.feed), new(tc.extracted)
		})
	}
	for _, tc := range cases {
		t.Run(tc.slug, func(t *testing.T) {
			got := entryOf(t, reader, tc.slug)
			article := articleOf(t, got)
			if article["preferred"] != tc.preferred {
				t.Errorf("preferred = %v, want %v", article["preferred"], tc.preferred)
			}
			if article["check"] != false {
				t.Error("check = true, want false once an extraction is stored")
			}
			if article["body"] != tc.extracted {
				t.Errorf("article body = %v, want the stored extraction", article["body"])
			}
			if got["body"] != tc.feed {
				t.Errorf("body = %v, want the feed text so the reader can switch back", got["body"])
			}
		})
	}
}

func TestEntriesWithoutAWebArticleShowTheirStoredText(t *testing.T) {
	client, reader, user := signedIn(t)
	sub := follow(client, user, "notes", nil)
	document := "<p>The whole document, filled at ingest.</p>"
	post(client, sub, "pathless", testNow, func(e *models.FeedEntry) {
		e.URL, e.ContentHTML, e.ExtractedBody = "", new("<p>Summary</p>"), new(document)
	})
	post(client, sub, "video", testNow, func(e *models.FeedEntry) {
		e.ContentType, e.ContentHTML = "video", new("<p>A video.</p>")
	})

	for slug, want := range map[string]string{"pathless": document, "video": "<p>A video.</p>"} {
		got := entryOf(t, reader, slug)
		if _, ok := got["article"]; ok {
			t.Errorf("%s: article = %v, want none", slug, got["article"])
		}
		if got["body"] != want {
			t.Errorf("%s: body = %v, want %q", slug, got["body"], want)
		}
	}
}

func TestTheReaderNeverSwitchesToAPageTheFeedSharesAcrossPosts(t *testing.T) {
	client, reader, user := signedIn(t)
	sub := follow(client, user, "quotes", nil)
	page := "https://quotes.example.com/"
	for i, slug := range []string{"before-extraction", "after-extraction", "third"} {
		post(client, sub, slug, testNow, func(e *models.FeedEntry) {
			e.URL, e.ContentHTML = page, new("<p>The less you say, the less you say wrong.</p>")
			if i == 1 {
				e.ExtractedBody = new("<p>" + words(900) + "</p>")
			}
		})
	}

	for _, slug := range []string{"before-extraction", "after-extraction"} {
		if article := articleOf(t, entryOf(t, reader, slug)); article["check"] != false || article["preferred"] != false {
			t.Errorf("%s: article = %v, want the feed text: three posts link the same page, so it is no one post's article", slug, article)
		}
	}
}

func TestALinkPostWithCommentaryIsNotFetched(t *testing.T) {
	client, reader, user := signedIn(t)
	for i, site := range []string{"https://notes.example.com", "http://192.0.2.10:8080/"} {
		rkey := []string{"notes", "local"}[i]
		sub := follow(client, user, rkey, func(f *models.Feed) { f.SiteURL = new(site) })
		post(client, sub, rkey+"-link", testNow, func(e *models.FeedEntry) {
			e.URL, e.ContentHTML = "https://other.example.org/article", new("<p>"+prose(articleVocabulary, 60)+"</p>")
		})
		if article := articleOf(t, entryOf(t, reader, rkey+"-link")); article["check"] != false {
			t.Errorf("%s: article = %v, want no fetch: the commentary is the post, the link goes to another site", site, article)
		}
	}
}
