package sources_test

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func reading(t *testing.T) (*laraveltest.Client, *laraveltest.Client, models.User) {
	t.Helper()
	client := tests.New(t, laraveltest.Env(map[string]string{"APP_URL": "https://app.example.com"}))
	reader, user, _ := tests.SignIn(t, client)
	return client, reader, user
}

func follows(client *laraveltest.Client, user models.User, rkey string, feed func(*models.Feed), sub ...func(*models.Subscription)) models.Subscription {
	created := client.Create(factories.Feed, func(f *models.Feed) {
		f.FeedURL = "https://" + rkey + ".example.com/feed.xml"
		if feed != nil {
			feed(f)
		}
	})
	return client.Create(factories.Subscription.For("user", user).For("feed", created), append([]func(*models.Subscription){func(s *models.Subscription) {
		s.Rkey, s.Kind = rkey, created.Kind
		if s.Kind == "" {
			s.Kind = "rss"
		}
	}}, sub...)...)
}

func sourcesByRkey(t *testing.T, reader *laraveltest.Client) map[string]map[string]any {
	t.Helper()
	res := reader.Get("/sources").AssertOK().AssertInertia("Sources/Index")
	out := map[string]map[string]any{}
	for _, source := range res.Prop[[]map[string]any]("sources") {
		out[source["rkey"].(string)] = source
	}
	return out
}

func at(value string) *time.Time {
	parsed, _ := time.Parse(time.RFC3339, value)
	return &parsed
}

func TestTheSourcesPageListsTheReadersSourcesByTitle(t *testing.T) {
	client, reader, user := reading(t)
	follows(client, user, "b", func(f *models.Feed) { f.Title = new("Beta") })
	follows(client, user, "a", func(f *models.Feed) { f.Title = new("zulu") }, func(s *models.Subscription) { s.Title = new("Alpha") })
	follows(client, client.Create(factories.User), "other", nil)

	res := reader.Get("/sources").AssertOK().AssertInertia("Sources/Index")

	sources := res.Prop[[]map[string]any]("sources")
	if len(sources) != 2 || sources[0]["title"] != "Alpha" || sources[1]["title"] != "Beta" {
		t.Errorf("sources = %v, want the reader's own, by title with the catalog title as fallback", sources)
	}
	res.AssertProp("newsletters", map[string]any{"active": []any{}, "stopped": []any{}})
	res.AssertProp("pendingFetches", 0)
}

func TestAPublicationFallsBackToItsCatalogTitle(t *testing.T) {
	client, reader, user := reading(t)
	follows(client, user, "3std", func(f *models.Feed) {
		f.FeedURL, f.Kind, f.Title = publication, "standardfeed", new("Example Publication")
	})

	got := sourcesByRkey(t, reader)["3std"]

	if got["kind"] != "standardfeed" || got["publication"] != publication || got["title"] != "Example Publication" {
		t.Errorf("source = %v", got)
	}
}

func TestPrimaryAndTagsRoundTrip(t *testing.T) {
	client, reader, user := reading(t)
	follows(client, user, "a", nil, func(s *models.Subscription) { s.IsPrimary, s.Tags = true, db.NewJSON([]string{"News", "Tech"}) })

	got := sourcesByRkey(t, reader)["a"]

	if got["primary"] != true || len(got["tags"].([]any)) != 2 {
		t.Errorf("source = %v", got)
	}
}

func TestFetchHealthTracksFailuresAndRecovery(t *testing.T) {
	client, reader, user := reading(t)
	follows(client, user, "failing", func(f *models.Feed) {
		f.LastFetchedAt, f.NextFetchAt, f.ConsecutiveFailures = at("2026-10-08T07:00:00Z"), at("2026-10-08T08:05:00Z"), 1
	})
	follows(client, user, "fine", func(f *models.Feed) {
		f.LastFetchedAt, f.NextFetchAt = at("2026-10-08T07:00:00Z"), at("2026-10-08T08:05:00Z")
	})
	follows(client, user, "new", nil)
	follows(client, user, "muted", func(f *models.Feed) { f.ConsecutiveFailures = 20 })
	follows(client, user, "almost", func(f *models.Feed) { f.ConsecutiveFailures = 19 })

	sources := sourcesByRkey(t, reader)

	if got := sources["failing"]; got["fetchStatus"] != "unavailable" || got["nextFetchAt"] != "2026-10-08T08:05:00Z" || got["lastFetchedAt"] != "2026-10-08T07:00:00Z" {
		t.Errorf("failing = %v", got)
	}
	if got := sources["fine"]; got["fetchStatus"] != "ready" || got["nextFetchAt"] != nil || got["lastFetchedAt"] != "2026-10-08T07:00:00Z" {
		t.Errorf("recovered = %v", got)
	}
	if got := sources["new"]; got["fetchStatus"] != "waiting" || got["lastFetchedAt"] != nil {
		t.Errorf("never fetched = %v", got)
	}
	if sources["muted"]["muted"] != true {
		t.Errorf("20 consecutive failures = %v, want muted", sources["muted"])
	}
	if _, present := sources["almost"]["muted"]; present {
		t.Errorf("19 consecutive failures = %v, want muted absent", sources["almost"])
	}
}

func TestGeneratedFeedsCarryTheirHealth(t *testing.T) {
	client, reader, user := reading(t)
	creator := client.Create(factories.User)
	webSource := func(id, health, reason string) {
		if _, err := db.Exec(client.Context(), `INSERT INTO web_sources (id, listing_key, listing_url, site_url, recipe, health, health_reason, created_by_user_id, setup_at, setup_health, setup_tried_at, created_at, updated_at)
VALUES (?, ?, ?, ?, '{}'::jsonb, ?, ?, ?, now(), ?, now(), now(), now())`, id, "key-"+id, "https://"+id+".example.com/", "https://"+id+".example.com", health, reason, creator.ID, health); err != nil {
			t.Fatal(err)
		}
	}
	webSource("unsure", models.WebSourceNeedsAttention, "Morgenblau isn't sure which links are posts")
	webSource("fine", models.WebSourceOK, "")
	follows(client, user, "1", func(f *models.Feed) { f.FeedURL = "https://app.example.com/feed/unsure" })
	follows(client, user, "2", func(f *models.Feed) { f.FeedURL = "https://app.example.com/web/fine" })
	follows(client, user, "3", nil)

	sources := sourcesByRkey(t, reader)

	if g, _ := sources["1"]["generated"].(map[string]any); g["health"] != "needs_attention" || g["healthReason"] != "Morgenblau isn't sure which links are posts" {
		t.Errorf("unsure generated feed = %v", sources["1"])
	}
	if g, _ := sources["2"]["generated"].(map[string]any); g["health"] != "ok" {
		t.Errorf("healthy generated feed must still say it is generated: %v", sources["2"])
	}
	if _, ok := sources["3"]["generated"]; ok {
		t.Errorf("an ordinary feed is not generated: %v", sources["3"])
	}
}

func TestFailingYouTubeFeedsAreFlaggedDuringAnOutage(t *testing.T) {
	const failingYouTube = "https://www.youtube.com/feeds/videos.xml?channel_id=UCexampleexampleexample1"
	for _, tc := range []struct {
		name           string
		failing, total int
		outage         bool
	}{
		{"half of the YouTube feeds failing", 3, 6, true},
		{"just under half failing", 3, 7, false},
		{"too few feeds to tell an outage from dead channels", 2, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, reader, user := reading(t)
			now := client.Now()
			follows(client, user, "1", func(f *models.Feed) { f.FeedURL, f.ConsecutiveFailures, f.LastFetchedAt = failingYouTube, 2, &now })
			follows(client, user, "2", func(f *models.Feed) { f.ConsecutiveFailures, f.LastFetchedAt = 2, &now })
			for i := 2; i <= tc.total; i++ {
				failures := int64(0)
				if i <= tc.failing {
					failures = 1
				}
				client.Create(factories.Feed, func(f *models.Feed) {
					f.FeedURL = "https://www.youtube.com/feeds/videos.xml?channel_id=UCexampleexampleexampl" + strconv.Itoa(10+i)
					f.ConsecutiveFailures, f.LastFetchedAt = failures, &now
				})
			}

			sources := sourcesByRkey(t, reader)

			if got := sources["1"]; (got["youtubeOutage"] == true) != tc.outage || got["fetchStatus"] != "unavailable" {
				t.Errorf("failing YouTube feed = %v, want outage %v and still unavailable", got, tc.outage)
			}
			if sources["2"]["youtubeOutage"] == true {
				t.Error("a failing blog is never blamed on YouTube")
			}
		})
	}
}

func TestASourcePageShowsTheSourceAndDefersItsEntries(t *testing.T) {
	client, reader, user := reading(t)
	sub := follows(client, user, "3la", func(f *models.Feed) {
		f.Title, f.SiteURL, f.IconURL = new("Example Feed"), new("https://example.com"), new("https://example.com/favicon.ico")
	}, func(s *models.Subscription) { s.IsPrimary, s.Tags = true, db.NewJSON([]string{"Tech", "Design"}) })
	for i := range 3 {
		client.Create(factories.FeedEntry, func(e *models.FeedEntry) {
			e.FeedID, e.PublishedAt = sub.FeedID, at("2026-05-2"+strconv.Itoa(i)+"T10:00:00Z")
		})
	}
	client.Create(factories.Save.For("user", user), func(s *models.Save) { s.FeedURL = new("https://3la.example.com/feed.xml") })

	res := reader.Get("/sources/3la").AssertOK().AssertInertia("Sources/Show").AssertProp("rkey", "3la").AssertDeferred("entries")

	source := res.Prop[map[string]any]("source")
	if source["title"] != "Example Feed" || source["faviconUrl"] != "https://example.com/favicon.ico" || source["lastPublishedAt"] != "2026-05-22T10:00:00Z" ||
		source["frequency"] == nil || source["totalEntries"] != float64(3) || source["savedByYou"] != float64(1) || source["primary"] != true {
		t.Errorf("source = %v", source)
	}
	entries := res.LoadDeferredProps().Prop[[]map[string]any]("entries")
	if len(entries) != 3 || entries[0]["publishedAt"] != "2026-05-22T10:00:00Z" || entries[0]["entrySlug"] == "" {
		t.Errorf("entries = %v, want newest first", entries)
	}
}

func TestAnotherReadersSourcePageIsEmpty(t *testing.T) {
	client, reader, _ := reading(t)
	follows(client, client.Create(factories.User), "3la", nil)

	res := reader.Get("/sources/3la").AssertOK().AssertInertia("Sources/Show").AssertProp("source", nil)

	if entries := res.LoadDeferredProps().Prop[[]map[string]any]("entries"); len(entries) != 0 {
		t.Errorf("entries = %v, want none", entries)
	}
}

func TestASourcePageListsAtMostTwoHundredEntries(t *testing.T) {
	client, reader, user := reading(t)
	sub := follows(client, user, "3la", nil)
	client.InsertMany(205, factories.FeedEntry, func(e *models.FeedEntry) { e.FeedID = sub.FeedID })

	entries := reader.Get("/sources/3la").LoadDeferredProps().Prop[[]map[string]any]("entries")

	if len(entries) != 200 {
		t.Errorf("entries = %d, want 200", len(entries))
	}
}

func TestPendingFetchesCountTheReadersRunningFetches(t *testing.T) {
	client, reader, user := reading(t)
	sub := follows(client, user, "3la", nil)
	other := client.Create(factories.User)
	for _, run := range []models.SyncRun{
		{UserID: &user.ID, FeedID: &sub.FeedID, Kind: models.SyncRunFetchFeed, Status: models.SyncRunPending, StartedAt: client.Now()},
		{UserID: &user.ID, FeedID: &sub.FeedID, Kind: models.SyncRunFetchFeed, Status: models.SyncRunDone, StartedAt: client.Now()},
		{UserID: &user.ID, Kind: models.SyncRunSyncUser, Status: models.SyncRunPending, StartedAt: client.Now()},
		{UserID: &other.ID, FeedID: &sub.FeedID, Kind: models.SyncRunFetchFeed, Status: models.SyncRunRunning, StartedAt: client.Now()},
	} {
		if err := model.Create(client.Context(), &run); err != nil {
			t.Fatal(err)
		}
	}

	reader.Get("/sources").AssertProp("pendingFetches", 1)
	reader.Get("/sources/3la").AssertProp("pendingFetches", 1)
}

func TestTheTagListIsTheDistinctSortedUnion(t *testing.T) {
	client, reader, user := reading(t)
	follows(client, user, "a", nil, func(s *models.Subscription) { s.Tags = db.NewJSON([]string{"News", "Tech"}) })
	follows(client, user, "b", nil, func(s *models.Subscription) { s.Tags = db.NewJSON([]string{"news", "apple", "Design"}) })

	res := reader.GetJSON("/sources/tags").AssertOK()

	var got struct{ Tags []string }
	if err := json.Unmarshal([]byte(res.Body), &got); err != nil {
		t.Fatal(err)
	}
	if want := []string{"apple", "Design", "News", "Tech"}; len(got.Tags) != 4 || got.Tags[0] != want[0] || got.Tags[3] != want[3] {
		t.Errorf("tags = %v, want %v", got.Tags, want)
	}
}

func TestAnEmptyTagListIsAnArray(t *testing.T) {
	_, reader, _ := reading(t)

	reader.GetJSON("/sources/tags").AssertOK().AssertExactJSON(map[string]any{"tags": []any{}})
}
