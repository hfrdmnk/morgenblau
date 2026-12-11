package reading_test

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"go.laravel.com/db"

	"app/database/factories"
	"app/models"
)

const day = 24 * time.Hour

func TestTheCatchupCoversTheSevenLocalDaysBeforeToday(t *testing.T) {
	client, reader, user := signedInAt(t, at("2026-11-28T00:30:00Z"))
	for i, published := range []string{"2026-11-20T07:59:59Z", "2026-11-20T08:00:00Z", "2026-11-27T07:59:59Z", "2026-11-27T08:00:00Z"} {
		post(client, follow(client, user, "s"+strconv.Itoa(i), nil), "p"+strconv.Itoa(i), at(published))
	}
	letters := newsletter(t, client, user, "Example Letters", models.NewsletterActive)
	inside := issue(t, client, letters, "Inside the week", at("2026-11-21T12:00:00Z"))
	issue(t, client, letters, "Today", at("2026-11-27T09:00:00Z"))

	catchup := deferred[map[string]any](t, inZone(reader, "America/Los_Angeles").Get("/catchup"), "Digest/Catchup", "catchup")

	got := slugsOf(catchup["entries"])
	slices.Sort(got)
	want := []string{inside.Slug, "p1", "p2"}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("entries = %v, want the seven Los Angeles days before today: %v", got, want)
	}
}

func TestTheCatchupRanksRarePostsAndNewslettersAboveBusySources(t *testing.T) {
	client, reader, user := signedIn(t)
	now := testNow
	busy := follow(client, user, "busy", nil)
	for i := range 30 {
		post(client, busy, "busy-"+strconv.Itoa(i), now.Add(-time.Duration(i+1)*time.Hour))
	}
	rare := follow(client, user, "rare", nil, func(s *models.Subscription) { s.IsPrimary = true })
	post(client, rare, "rare-before", now.Add(-47*day))
	post(client, rare, "rare-post", now.Add(-2*day))
	letters := newsletter(t, client, user, "Example Letters", models.NewsletterActive)
	issue(t, client, letters, "Long ago", now.Add(-203*day))
	letter := issue(t, client, letters, "A rare letter", now.Add(-3*day))
	strangers := follow(client, client.Create(factories.User), "strangers", nil)
	post(client, strangers, "not-yours", now.Add(-4*day))

	catchup := deferred[map[string]any](t, inZone(reader, "UTC").Get("/catchup"), "Digest/Catchup", "catchup")

	entries := entriesOf(catchup["entries"])
	if got, want := slugsOf(catchup["entries"]), []string{letter.Slug, "rare-post", "busy-29"}; !slices.Equal(got, want) {
		t.Fatalf("entries = %v, want %v: one post per source, the rarest first", got, want)
	}
	if source := entries[0]["source"].(map[string]any); source["kind"] != "newsletter" || source["id"] != letters.ID {
		t.Errorf("letter source = %v", source)
	}
	if source := entries[1]["source"].(map[string]any); source["rkey"] != "rare" || source["primary"] != true {
		t.Errorf("post source = %v", source)
	}
}

func TestAnOpenedPostSinksBelowOneNearlyAsRareButStaysAboveCommonOnes(t *testing.T) {
	now := at("2026-07-10T00:30:00Z")
	client, reader, user := signedInAt(t, now)
	sources := map[string]struct {
		gap   time.Duration
		posts int
		first time.Duration
	}{
		"weekly":   {7 * day, 13, day},
		"monthly":  {30 * day, 3, 2 * day},
		"biweekly": {20 * day, 5, 3 * day},
	}
	for name, source := range sources {
		sub := follow(client, user, name, nil)
		for i := range source.posts {
			post(client, sub, name+"-"+strconv.Itoa(i), now.Add(-source.first-time.Duration(i)*source.gap))
		}
	}
	ranked := func() []string {
		return slugsOf(reader.Get("/catchup").LoadDeferredProps().Prop[map[string]any]("catchup")["entries"])
	}
	if got := ranked(); !slices.Equal(got, []string{"monthly-0", "biweekly-0", "weekly-0"}) {
		t.Fatalf("before opening = %v", got)
	}

	client.TravelTo(now.Add(-40 * time.Minute))
	reader.Post("/entry/monthly-0/open", nil).AssertNoContent()
	client.TravelTo(now)

	if got := ranked(); !slices.Equal(got, []string{"biweekly-0", "monthly-0", "weekly-0"}) {
		t.Errorf("after opening = %v", got)
	}
}

func TestOpeningAPostRecordsItOnceAndOnlyForAFollower(t *testing.T) {
	client, reader, user := signedIn(t)
	entry := post(client, follow(client, user, "notes", nil), "followed", at("2026-07-10T08:00:00Z"))
	stranger := follow(client, client.Create(factories.User), "stranger", nil)
	post(client, stranger, "elsewhere", at("2026-07-10T08:00:00Z"))

	reader.Post("/entry/followed/open", nil).AssertNoContent()
	client.Travel(time.Hour)
	reader.Post("/entry/followed/open", nil).AssertNoContent()
	reader.Post("/entry/elsewhere/open", nil).AssertNotFound()
	reader.Post("/entry/missing/open", nil).AssertNotFound()

	client.AssertDatabaseCount("entry_opens", 1)
	client.AssertDatabaseHas("entry_opens", db.Values{"user_id": user.ID, "feed_entry_id": entry.ID, "opened_at": testNow})
}

func TestTheReaderStepsThroughTheCatchupItCameFrom(t *testing.T) {
	client, reader, user := signedIn(t)
	post(client, follow(client, user, "a", nil), "older", testNow.Add(-3*day))
	post(client, follow(client, user, "b", nil), "today", testNow.Add(-time.Hour))

	res := reader.Get("/entries?from=%2Fcatchup&timezone=UTC").AssertOK()

	if got := slugsOf(res.JSON[map[string]any]()["entries"]); !slices.Equal(got, []string{"older"}) {
		t.Errorf("entries = %v, want the past week without today", got)
	}
}

func TestTheCatchupTellsAReaderWithoutSourcesFromAQuietWeek(t *testing.T) {
	client, reader, user := signedIn(t)
	hasSources := func() any {
		return reader.Get("/catchup").AssertDeferred("hasSources").LoadDeferredProps().Prop[any]("hasSources")
	}

	if got := hasSources(); got != false {
		t.Fatalf("hasSources = %v with nothing followed", got)
	}
	follow(client, user, "feed", nil)
	if got := hasSources(); got != true {
		t.Fatalf("hasSources = %v with a followed feed", got)
	}
}

func TestTheCatchupReportsASyncThatIsStillCollecting(t *testing.T) {
	client, reader, user := signedIn(t)
	catchup := func() map[string]any {
		return deferred[map[string]any](t, reader.Get("/catchup"), "Digest/Catchup", "catchup")
	}

	if got := catchup()["hasActiveJob"]; got != false {
		t.Fatalf("hasActiveJob = %v before any sync", got)
	}
	trigger := "manual"
	client.Create(factories.SyncRun, func(r *models.SyncRun) { r.UserID, r.Trigger, r.Status = &user.ID, &trigger, models.SyncRunRunning })

	if got := catchup()["hasActiveJob"]; got != true {
		t.Errorf("hasActiveJob = %v, want true while a sync runs", got)
	}
}
