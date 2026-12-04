package reading_test

import (
	"slices"
	"testing"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestGuestsAreSentToSignInFromTheDigestCatchupAndReader(t *testing.T) {
	client := tests.New(t)

	for _, path := range []string{"/", "/catchup", "/entry/example"} {
		client.WithoutRedirects().Get(path).AssertRedirect("/login")
	}
	for _, path := range []string{"/api/entries/example/image", "/api/entries/example/images?src=x", "/api/favicon?feed=x", "/api/avatars/did:plc:example/cid"} {
		client.Get(path).AssertUnauthorized()
	}
}

func TestTheDigestDefersTodaysPostsFromTheReadersOwnSources(t *testing.T) {
	client, reader, user := signedIn(t)
	sub := follow(client, user, "notes", func(f *models.Feed) {
		f.Title, f.IconURL = new("Catalog Notes"), new("https://notes.example.com/icon.png")
	}, func(s *models.Subscription) { s.Title = new("Example Notes") })
	post(client, sub, "today", at("2026-07-10T08:00:00Z"), func(e *models.FeedEntry) { e.ContentHTML = new("<p>Body</p>") })
	post(client, sub, "yesterday", at("2026-07-09T23:59:59Z"))
	post(client, sub, "undated", at("2026-07-10T09:00:00Z"), func(e *models.FeedEntry) { e.PublishedAt = nil })
	stranger := follow(client, client.Create(factories.User), "stranger", nil)
	post(client, stranger, "elsewhere", at("2026-07-10T09:00:00Z"))

	digest := digestOf(t, reader, "/")

	if digest["date"] != "2026-07-10" || digest["hasActiveJob"] != false {
		t.Errorf("digest = %v, want today's date and no active sync", digest)
	}
	entries := entriesOf(digest["entries"])
	if got := slugsOf(digest["entries"]); !slices.Equal(got, []string{"today"}) {
		t.Fatalf("entries = %v, want only the reader's post from today", got)
	}
	got := entries[0]
	source := got["source"].(map[string]any)
	if got["title"] != "Post today" || got["body"] != "<p>Body</p>" || got["contentType"] != "blogpost" || got["publishedAt"] != "2026-07-10T08:00:00Z" ||
		got["url"] != "https://notes.example.com/posts/today" || got["savedState"] != nil {
		t.Errorf("entry = %v", got)
	}
	if source["title"] != "Example Notes" || source["rkey"] != "notes" || source["feedUrl"] != "https://notes.example.com/feed.xml" ||
		source["siteUrl"] != "https://notes.example.com" || source["faviconUrl"] != "https://notes.example.com/icon.png" || source["primary"] != nil {
		t.Errorf("source = %v", source)
	}
}

func TestTheDigestDayFollowsTheReadersTimeZone(t *testing.T) {
	cases := []struct {
		name, date, zone string
		in, out          []string
	}{
		{"Zurich summer day", "2026-07-10", "Europe/Zurich", []string{"2026-07-09T22:00:00Z", "2026-07-10T21:59:59Z"}, []string{"2026-07-09T21:59:59Z", "2026-07-10T22:00:00Z"}},
		{"spring forward is 23 hours", "2026-03-29", "Europe/Zurich", []string{"2026-03-28T23:00:00Z", "2026-03-29T21:59:59Z"}, []string{"2026-03-28T22:59:59Z", "2026-03-29T22:00:00Z"}},
		{"fall back is 25 hours", "2026-10-25", "Europe/Zurich", []string{"2026-10-24T22:00:00Z", "2026-10-25T22:59:59Z"}, []string{"2026-10-24T21:59:59Z", "2026-10-25T23:00:00Z"}},
		{"no zone reads as UTC", "2026-07-10", "", []string{"2026-07-10T00:00:00Z"}, []string{"2026-07-09T23:59:59Z", "2026-07-11T00:00:00Z"}},
		{"an unknown zone reads as UTC", "2026-07-10", "Mars/Olympus", []string{"2026-07-10T00:00:00Z"}, []string{"2026-07-09T23:59:59Z"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, reader, user := signedInAt(t, at("2026-11-01T12:00:00Z"))
			sub := follow(client, user, "zone", nil)
			for _, published := range append(slices.Clone(tc.in), tc.out...) {
				post(client, sub, "at-"+published, at(published))
			}
			var want []string
			for _, published := range slices.Backward(tc.in) {
				want = append(want, "at-"+published)
			}

			digest := digestOf(t, inZone(reader, tc.zone), "/?date="+tc.date)

			if got := slugsOf(digest["entries"]); !slices.Equal(got, want) || digest["date"] != tc.date {
				t.Errorf("digest %v = %v, want %v", digest["date"], got, want)
			}
		})
	}
}

func TestTheDigestShowsTodayForAMissingUnreadableOrFutureDate(t *testing.T) {
	client, reader, user := signedIn(t)
	sub := follow(client, user, "today", nil)
	post(client, sub, "now", at("2026-07-10T09:00:00Z"))

	for _, path := range []string{"/", "/?date=not-a-date", "/?date=2026-02-30", "/?date=2026-07-11"} {
		digest := digestOf(t, reader, path)
		if digest["date"] != "2026-07-10" || !slices.Equal(slugsOf(digest["entries"]), []string{"now"}) {
			t.Errorf("%s: digest = %v, want today's", path, digest)
		}
	}
}

func TestPrimarySourcesLeadTheDigestAndNewsletterIssuesJoinItByTime(t *testing.T) {
	client, reader, user := signedIn(t)
	ordinary := follow(client, user, "ordinary", nil)
	primary := follow(client, user, "primary", nil, func(s *models.Subscription) { s.IsPrimary = true })
	post(client, ordinary, "ordinary-late", at("2026-07-10T11:00:00Z"))
	post(client, primary, "primary-early", at("2026-07-10T06:00:00Z"))
	post(client, ordinary, "ordinary-early", at("2026-07-10T07:00:00Z"))
	letters := newsletter(t, client, user, "Example Letters", models.NewsletterActive)
	stopped := newsletter(t, client, user, "Example Stopped", models.NewsletterStopped)
	lead := newsletter(t, client, user, "Example Lead", models.NewsletterActive, func(s *models.NewsletterSource) { s.IsPrimary = true })
	letter := issue(t, client, letters, "Midday letter", at("2026-07-10T09:00:00Z"))
	issue(t, client, stopped, "Stopped letter", at("2026-07-10T10:00:00Z"))
	issue(t, client, letters, "Yesterday's letter", at("2026-07-09T10:00:00Z"))
	leading := issue(t, client, lead, "Lead letter", at("2026-07-10T05:00:00Z"))
	other := newsletter(t, client, client.Create(factories.User), "Someone Else's", models.NewsletterActive)
	issue(t, client, other, "Not yours", at("2026-07-10T10:30:00Z"))

	digest := digestOf(t, reader, "/")

	want := []string{"primary-early", leading.Slug, "ordinary-late", letter.Slug, "ordinary-early"}
	if got := slugsOf(digest["entries"]); !slices.Equal(got, want) {
		t.Fatalf("entries = %v, want primary sources first, then by time with the newsletter issue among the posts: %v", got, want)
	}
	entries := entriesOf(digest["entries"])
	if source := entries[0]["source"].(map[string]any); source["primary"] != true || source["rkey"] != "primary" {
		t.Errorf("primary source = %v", source)
	}
	issueEntry := entries[3]
	if issueEntry["contentType"] != "newsletter" || issueEntry["title"] != "Midday letter" || issueEntry["source"].(map[string]any)["id"] != letters.ID ||
		issueEntry["source"].(map[string]any)["kind"] != "newsletter" {
		t.Errorf("issue = %v", issueEntry)
	}
	if source := entries[1]["source"].(map[string]any); source["primary"] != true || source["kind"] != "newsletter" {
		t.Errorf("primary newsletter source = %v", source)
	}
}

func TestTheDigestPointsUsableImagesAtTheImageProxy(t *testing.T) {
	client, reader, user := signedIn(t)
	sub := follow(client, user, "pictures", nil)
	withImage := func(image string) func(*models.FeedEntry) {
		return func(e *models.FeedEntry) { e.Metadata = new(db.NewJSON(map[string]any{"image": image})) }
	}
	post(client, sub, "relative", at("2026-07-10T10:00:00Z"), withImage("/img/a.jpg"))
	post(client, sub, "script", at("2026-07-10T09:00:00Z"), withImage("javascript:alert(1)"))
	post(client, sub, "none", at("2026-07-10T08:00:00Z"))

	entries := entriesOf(digestOf(t, reader, "/")["entries"])

	want := map[string]any{"relative": "/api/entries/relative/image", "script": nil, "none": nil}
	for _, entry := range entries {
		if entry["image"] != want[entry["entrySlug"].(string)] {
			t.Errorf("%s: image = %v, want %v", entry["entrySlug"], entry["image"], want[entry["entrySlug"].(string)])
		}
	}
	if metadata := entries[0]["metadata"]; metadata != `{"image":"/img/a.jpg"}` {
		t.Errorf("metadata = %v, want the stored metadata as the JSON text the reader parses", metadata)
	}
}

func TestTheDigestReportsASyncThatIsStillCollecting(t *testing.T) {
	client, reader, user := signedIn(t)

	if digest := digestOf(t, reader, "/"); digest["hasActiveJob"] != false {
		t.Fatalf("hasActiveJob = %v before any sync", digest["hasActiveJob"])
	}
	trigger := "manual"
	run := models.SyncRun{UserID: &user.ID, Kind: models.SyncRunSyncUser, Trigger: &trigger, Status: models.SyncRunRunning, StartedAt: date.Now(client.Context())}
	if err := model.Create(client.Context(), &run); err != nil {
		t.Fatal(err)
	}

	if digest := digestOf(t, reader, "/"); digest["hasActiveJob"] != true {
		t.Errorf("hasActiveJob = %v, want true while a sync runs", digest["hasActiveJob"])
	}
}

func TestTheDigestTellsAReaderWithoutSourcesFromAQuietDay(t *testing.T) {
	client, reader, user := signedIn(t)
	hasSources := func() any {
		return reader.Get("/").AssertDeferred("hasSources").LoadDeferredProps().Prop[any]("hasSources")
	}

	if got := hasSources(); got != false {
		t.Fatalf("hasSources = %v with nothing followed", got)
	}
	newsletter(t, client, user, "Example Stopped", models.NewsletterStopped)
	if got := hasSources(); got != false {
		t.Fatalf("hasSources = %v with only a stopped newsletter", got)
	}
	follow(client, user, "feed", nil)
	if got := hasSources(); got != true {
		t.Fatalf("hasSources = %v with a followed feed", got)
	}

	reader, user, _ = tests.SignIn(t, client)
	newsletter(t, client, user, "Example Letters", models.NewsletterActive)
	if got := hasSources(); got != true {
		t.Fatalf("hasSources = %v with an active newsletter", got)
	}
}

func TestTheReaderStepsThroughTheDigestDayItCameFrom(t *testing.T) {
	client, reader, user := signedIn(t)
	sub := follow(client, user, "steps", nil)
	post(client, sub, "a", at("2026-07-09T23:30:00Z"))
	post(client, sub, "b", at("2026-07-09T21:00:00Z"))
	post(client, sub, "c", at("2026-07-10T08:00:00Z"))

	res := reader.Get("/entries?from=2026-07-10&timezone=Europe%2FZurich").AssertOK()

	if got := slugsOf(res.JSON[map[string]any]()["entries"]); !slices.Equal(got, []string{"c", "a"}) {
		t.Errorf("entries = %v, want the Zurich day's posts newest first", got)
	}
	if got := res.Header.Get("Cache-Control"); got != "private, no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
}
