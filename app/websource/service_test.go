package websource

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"testing"
	"time"

	"go.laravel.com/db"
)

func TestCreateStoresSetupItemsAsHistory(t *testing.T) {
	env := newTestEnv(t)
	preview, err := env.service.Create(env.ctx, env.uid(testDID), "https://news.example.com/", "")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[a-z2-7]{26}$`).MatchString(preview.Source.ID) {
		t.Errorf("id = %q, want 128 random bits as lowercase base32", preview.Source.ID)
	}
	if want := testBase + "/feed/" + preview.Source.ID; preview.Source.FeedURL != want {
		t.Errorf("feed URL = %q, want %q", preview.Source.FeedURL, want)
	}
	if preview.Source.Title != "Example Publication" || preview.Source.SiteURL != "https://news.example.com/" || preview.Source.Health != HealthOK {
		t.Errorf("source = %+v", preview.Source)
	}
	if preview.ItemCount != 3 {
		t.Errorf("item count = %d, want 3 after deduping by URL", preview.ItemCount)
	}
	var urls []string
	for _, it := range preview.Items {
		urls = append(urls, it.URL)
	}
	want := []string{"https://news.example.com/posts/third", "https://news.example.com/posts/first", "https://news.example.com/posts/second"}
	if !slices.Equal(urls, want) {
		t.Errorf("preview order = %v, want dated newest first, then undated history", urls)
	}

	items := storedItemsOf(t, env, preview.Source.ID)
	for url, it := range items {
		if !it.history {
			t.Errorf("%s: setup item not stored as history", url)
		}
		if it.firstSeen != "2026-10-10T09:00:00Z" {
			t.Errorf("%s: first seen = %q", url, it.firstSeen)
		}
	}
	if got := items["https://news.example.com/posts/second"].published; got != nil {
		t.Errorf("undated item stored with date %q", *got)
	}
	if got := items["https://news.example.com/posts/third"]; got.published == nil || *got.published != "2026-10-08T08:00:00Z" || got.title != "Third post" {
		t.Errorf("dated item = %+v", got)
	}

	row, err := findSource(env.ctx, preview.Source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if row.CreatedByUserID != env.uid(testDID) || string(canonical(row.SetupCost.V)) != `{"inputTokens":0,"judgeCalls":0,"outputTokens":0,"stages":["heuristic"],"usd":0}` {
		t.Errorf("creator = %d, cost = %s", row.CreatedByUserID, row.SetupCost.V)
	}
	if nextPoll := stampPtr(row.NextPollAt); nextPoll == nil || *nextPoll != "2026-10-10T09:30:00Z" {
		t.Errorf("next poll = %v, want one interval after setup", nextPoll)
	}
	if polls := pollCount(t, env, preview.Source.ID); polls != 1 {
		t.Errorf("good polls = %d, want the setup recorded as the first", polls)
	}
}

func TestCreateCapsExcerpts(t *testing.T) {
	env := newTestEnv(t)
	long := ""
	for range 100 {
		long += "word "
	}
	env.gen.generated.Items = []Item{{URL: "https://news.example.com/posts/long", Title: "Long", Excerpt: long}}
	preview, err := env.service.Create(env.ctx, env.uid(testDID), "https://news.example.com/", "")
	if err != nil {
		t.Fatal(err)
	}
	got := []rune(storedItemsOf(t, env, preview.Source.ID)["https://news.example.com/posts/long"].excerpt)
	if len(got) > maxExcerptRunes+1 || got[len(got)-1] != '…' {
		t.Errorf("excerpt = %q, want at most %d runes ending in an ellipsis", string(got), maxExcerptRunes)
	}
}

func TestCreateReusesTheSourceForTheSameSite(t *testing.T) {
	env := newTestEnv(t)
	first, err := env.service.Create(env.ctx, env.uid(testDID), "https://news.example.com/blog/", "")
	if err != nil {
		t.Fatal(err)
	}
	again, err := env.service.Create(env.ctx, env.uid("did:plc:other"), "HTTPS://WWW.News.Example.com/blog#latest", "")
	if err != nil {
		t.Fatal(err)
	}
	if again.Source.ID != first.Source.ID {
		t.Errorf("second create made %q, want the existing %q", again.Source.ID, first.Source.ID)
	}
	if len(env.gen.setups) != 1 {
		t.Errorf("setups = %d, want reuse without regenerating", len(env.gen.setups))
	}
	if again.ItemCount != 3 || len(again.Items) != 3 {
		t.Errorf("reused preview = %+v", again)
	}
}

func TestCreateStampsAReusedSourceAsOfferedSoTheSweepKeepsIt(t *testing.T) {
	env := newTestEnv(t)
	first, err := env.service.Create(env.ctx, env.uid(testDID), "https://news.example.com/blog/", "")
	if err != nil {
		t.Fatal(err)
	}
	env.advance(ServedGrace + 24*time.Hour)
	if _, err := env.service.Create(env.ctx, env.uid("did:plc:other"), "https://news.example.com/blog/", ""); err != nil {
		t.Fatal(err)
	}
	row, err := findSource(env.ctx, first.Source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if row.OfferedAt == nil || !row.OfferedAt.Equal(env.now()) {
		t.Errorf("offered_at = %v, want the reuse's time so the sweep's grace starts again", row.OfferedAt)
	}
}

func TestCreateNeverHandsOutASourceDeletedDuringARegeneration(t *testing.T) {
	env := newTestEnv(t)
	env.gen.generated.Health = HealthNeedsAttention
	if _, err := env.service.Create(env.ctx, env.uid(testDID), "https://news.example.com/", ""); err != nil {
		t.Fatal(err)
	}
	env.advance(time.Hour)
	env.gen.setupErr = errors.New("the site timed out")
	env.gen.beforeSetup = func(context.Context) {
		if _, err := db.Table("web_sources").Where("offered_at", "<", env.now().Add(-time.Minute)).Delete(env.ctx); err != nil {
			t.Error(err)
		}
	}
	p, err := env.service.Create(env.ctx, env.uid("did:plc:other"), "https://news.example.com/", "")
	if err != nil {
		t.Fatal(err)
	}
	if env.gen.setupCount() != 2 {
		t.Fatalf("setups = %d, want the stale unsure source regenerated", env.gen.setupCount())
	}
	if _, err := findSource(env.ctx, p.Source.ID); err != nil {
		t.Fatalf("the preview names source %s, which a sweep keyed on offered_at deleted while it regenerated: %v", p.Source.ID, err)
	}
}

func TestCreateWithAnchorRerunsSetupAndMergesItems(t *testing.T) {
	env := newTestEnv(t)
	env.gen.generated.Health = HealthNeedsAttention
	first, err := env.service.Create(env.ctx, env.uid(testDID), "https://news.example.com/", "")
	if err != nil {
		t.Fatal(err)
	}
	if !first.Source.NeedsAnchor {
		t.Fatal("first setup should ask for an anchor")
	}

	env.advance(time.Hour)
	env.gen.generated = Generated{
		Recipe: json.RawMessage(`{"version":1,"mode":"css"}`), Title: "Example Publication", SiteURL: "https://news.example.com/", Health: HealthOK,
		Items:       []Item{{URL: "https://news.example.com/stories/a", Title: "Story A"}},
		Fingerprint: Fingerprint{URLTemplate: "news.example.com/stories/*"},
	}
	anchored, err := env.service.Create(env.ctx, env.uid(testDID), "https://news.example.com/", "https://news.example.com/stories/a")
	if err != nil {
		t.Fatal(err)
	}
	if anchored.Source.ID != first.Source.ID {
		t.Errorf("anchored setup made a new source %q, want %q", anchored.Source.ID, first.Source.ID)
	}
	if got := env.gen.anchors; !slices.Equal(got, []string{"", "https://news.example.com/stories/a"}) {
		t.Errorf("anchors passed to setup = %v", got)
	}
	if anchored.Source.Health != HealthOK || anchored.Source.NeedsAnchor || anchored.ItemCount != 4 {
		t.Errorf("anchored preview = %+v", anchored)
	}
	items := storedItemsOf(t, env, first.Source.ID)
	if len(items) != 4 || !items["https://news.example.com/stories/a"].history || !items["https://news.example.com/posts/third"].history {
		t.Errorf("items = %+v, want the anchored setup's history joined to the items readers already saw", items)
	}
	if got := pollCount(t, env, first.Source.ID); got != 1 {
		t.Errorf("good polls = %d, want only the anchored setup's", got)
	}
	if recipe := recipeOf(t, env, first.Source.ID); recipe != canon(`{"version":1,"mode":"css"}`) {
		t.Errorf("recipe = %s", recipe)
	}
}

func TestCreateRejectsUnsafeURLs(t *testing.T) {
	for _, tc := range []struct{ name, listing, anchor string }{
		{"empty", "", ""},
		{"ftp", "ftp://news.example.com/", ""},
		{"credentials", "https://user:secret@news.example.com/", ""},
		{"no host", "https:///posts", ""},
		{"relative", "/posts", ""},
		{"bad anchor scheme", "https://news.example.com/", "javascript:alert(1)"},
		{"anchor with credentials", "https://news.example.com/", "https://user@news.example.com/a"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			if _, err := env.service.Create(env.ctx, env.uid(testDID), tc.listing, tc.anchor); !errors.Is(err, ErrInvalidURL) {
				t.Errorf("err = %v, want ErrInvalidURL", err)
			}
			if len(env.gen.setups) != 0 {
				t.Error("generator ran for an invalid URL")
			}
		})
	}
}

func TestCreateReportsGenerationFailureAndStoresNothing(t *testing.T) {
	env := newTestEnv(t)
	env.gen.setupErr = errors.New("connection refused")
	if _, err := env.service.Create(env.ctx, env.uid(testDID), "https://news.example.com/", ""); !errors.Is(err, ErrGeneration) {
		t.Fatalf("err = %v, want ErrGeneration", err)
	}
	if n := env.count(`SELECT COUNT(*) FROM web_sources`); n != 0 {
		t.Errorf("web sources = %d, want none after a failed setup", n)
	}
}

func TestCreateStoresASiteThatBlocksUs(t *testing.T) {
	env := newTestEnv(t)
	env.gen.generated = Generated{Recipe: json.RawMessage(`{}`), SiteURL: "https://news.example.com/", Health: HealthBlockedBySite, HealthReason: "403 on the listing"}
	preview, err := env.service.Create(env.ctx, env.uid(testDID), "https://news.example.com/", "")
	if err != nil {
		t.Fatal(err)
	}
	if preview.Source.Health != HealthBlockedBySite || preview.Source.HealthReason != "403 on the listing" || preview.ItemCount != 0 || preview.Items == nil {
		t.Errorf("preview = %+v", preview)
	}
	if preview.Source.Title != "news.example.com" {
		t.Errorf("title = %q, want the host when the page has none", preview.Source.Title)
	}
}

func TestCreateWithoutGeneratorIsUnavailable(t *testing.T) {
	env := newTestEnv(t)
	env.service.gen = nil
	if _, err := env.service.Create(env.ctx, env.uid(testDID), "https://news.example.com/", ""); !errors.Is(err, ErrUnavailable) {
		t.Errorf("err = %v, want ErrUnavailable", err)
	}
}

func TestListingKeyNormalizesTheSite(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"https://news.example.com/", "news.example.com"},
		{"https://WWW.News.Example.com/blog/#top", "news.example.com/blog"},
		{"http://news.example.com/blog", "news.example.com/blog"},
		{"http://news.example.com/blog?page=1", "news.example.com/blog?page=1"},
		{"https://news.example.com/blog?utm_source=x&ref=y&UTM_Medium=z", "news.example.com/blog"},
		{"https://news.example.com/blog?ref=y&section=world", "news.example.com/blog?section=world"},
		{"https://news.example.com:8443/blog//", "news.example.com:8443/blog"},
	} {
		u, err := parseHTTPURL(tc.in)
		if err != nil {
			t.Fatalf("%s: %v", tc.in, err)
		}
		if got := listingKey(u); got != tc.want {
			t.Errorf("listingKey(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCreateRegeneratesAStaleUnhealthySourceOnReuse(t *testing.T) {
	env := newTestEnv(t)
	env.gen.generated.Health = HealthNeedsAttention
	first, err := env.service.Create(env.ctx, env.uid(testDID), "https://news.example.com/", "")
	if err != nil {
		t.Fatal(err)
	}
	env.advance(5 * time.Minute)
	if _, err := env.service.Create(env.ctx, env.uid(testDID), "https://news.example.com/", ""); err != nil {
		t.Fatal(err)
	}
	if len(env.gen.setups) != 1 {
		t.Fatalf("setups = %d, want a recent verdict reused", len(env.gen.setups))
	}

	env.advance(6 * time.Minute)
	env.gen.generated.Health = HealthOK
	again, err := env.service.Create(env.ctx, env.uid(testDID), "https://news.example.com/", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(env.gen.setups) != 2 || again.Source.ID != first.Source.ID || again.Source.Health != HealthOK {
		t.Errorf("setups = %d, preview = %+v; want the stale unhealthy source regenerated in place", len(env.gen.setups), again.Source)
	}

	env.advance(time.Hour)
	if _, err := env.service.Create(env.ctx, env.uid(testDID), "https://news.example.com/", ""); err != nil {
		t.Fatal(err)
	}
	if len(env.gen.setups) != 2 {
		t.Errorf("setups = %d, want a healthy source reused however old", len(env.gen.setups))
	}
}

func TestCreateRateLimitsGenerationsPerReader(t *testing.T) {
	env := newTestEnv(t)
	env.service.perHour = 2
	for _, site := range []string{"https://a.example.com/", "https://b.example.com/"} {
		if _, err := env.service.Create(env.ctx, env.uid(testDID), site, ""); err != nil {
			t.Fatal(err)
		}
	}
	_, err := env.service.Create(env.ctx, env.uid(testDID), "https://c.example.com/", "")
	var limited *RateLimitError
	if !errors.As(err, &limited) || limited.RetryAfter <= 0 || limited.RetryAfter > time.Hour {
		t.Fatalf("third generation err = %v, want a RateLimitError with the limiter's wait", err)
	}
	if len(env.gen.setups) != 2 {
		t.Errorf("setups = %d, want the limited request to generate nothing", len(env.gen.setups))
	}
	if _, err := env.service.Create(env.ctx, env.uid(testDID), "https://a.example.com/", ""); err != nil {
		t.Errorf("reusing a healthy source counted against the limit: %v", err)
	}
	if _, err := env.service.Create(env.ctx, env.uid("did:plc:other"), "https://c.example.com/", ""); err != nil {
		t.Errorf("another reader was limited: %v", err)
	}
}
