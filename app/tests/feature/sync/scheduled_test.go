package sync_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/syncengine"
	"app/tests"
)

var sweepStart = time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)

func follow(client *laraveltest.Client, user models.User, feed models.Feed) models.Subscription {
	return client.Create(factories.Subscription.For("user", &user).For("feed", &feed))
}

func unfollow(t *testing.T, client *laraveltest.Client, sub models.Subscription) {
	t.Helper()
	if _, err := db.Table("subscriptions").WhereEq("id", sub.ID).Delete(client.Context()); err != nil {
		t.Fatal(err)
	}
}

func sweepAt(t *testing.T, client *laraveltest.Client, at time.Time) {
	t.Helper()
	client.TravelTo(at)
	if err := syncengine.SweepUnfollowedFeeds(client.Context()); err != nil {
		t.Fatal(err)
	}
}

func feedWithEntry(client *laraveltest.Client, feedURL string) models.Feed {
	feed := catalogFeed(client, feedURL)
	client.Create(factories.FeedEntry.For("feed", &feed), func(e *models.FeedEntry) { e.URL = feedURL + "/post" })
	return feed
}

func TestTheGlobalRefreshFetchesOnlyFollowedFeedsThatAreDue(t *testing.T) {
	client := tests.New(t).TravelTo(sweepStart)
	user := client.Create(factories.User)
	due, overdue, backedOff, unfollowed := newFeedServer(t, ""), newFeedServer(t, ""), newFeedServer(t, ""), newFeedServer(t, "")
	allowFeeds(client, due, overdue, backedOff, unfollowed)
	past, future := sweepStart.Add(-time.Minute), sweepStart.Add(time.Hour)
	for _, tc := range []struct {
		server   *feedServer
		next     *time.Time
		followed bool
	}{{due, nil, true}, {overdue, &past, true}, {backedOff, &future, true}, {unfollowed, nil, false}} {
		tc.server.serve(http.StatusOK, rssLinked(tc.server.URL+"/", ""))
		feed := catalogFeed(client, tc.server.URL+"/feed.xml", func(f *models.Feed) { f.NextFetchAt = tc.next })
		if tc.followed {
			follow(client, user, feed)
		}
	}

	if err := syncengine.RefreshDueFeeds(client.Context()); err != nil {
		t.Fatal(err)
	}

	for name, tc := range map[string]struct {
		server *feedServer
		want   int
	}{"due": {due, 1}, "overdue": {overdue, 1}, "backed off": {backedOff, 0}, "unfollowed": {unfollowed, 0}} {
		if got := tc.server.requests(); got != tc.want {
			t.Errorf("%s feed requests = %d, want %d", name, got, tc.want)
		}
	}
}

func TestAFailingFeedDoesNotStopTheGlobalRefresh(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	broken, healthy := newFeedServer(t, ""), newFeedServer(t, "")
	allowFeeds(client, broken, healthy)
	broken.serve(http.StatusInternalServerError, "")
	healthy.serve(http.StatusOK, rssLinked(healthy.URL+"/", `<item><title>Post</title><link>https://site.example.com/post</link><guid>post</guid></item>`))
	follow(client, user, catalogFeed(client, broken.URL+"/feed.xml"))
	follow(client, user, catalogFeed(client, healthy.URL+"/feed.xml"))

	if err := syncengine.RefreshDueFeeds(client.Context()); err != nil {
		t.Fatal(err)
	}
	entryOf(t, client.Context(), healthy.URL+"/feed.xml", "post")
	if got := feedAt(t, client.Context(), broken.URL+"/feed.xml").ConsecutiveFailures; got != 1 {
		t.Errorf("broken feed failures = %d, want 1", got)
	}
}

func TestTheSweepDeletesAFeedOnlyAfterItWentUnfollowedForTheWholeGrace(t *testing.T) {
	client := tests.New(t).TravelTo(sweepStart)
	alice, bob := client.Create(factories.User), client.Create(factories.User)
	kept, dropped := feedWithEntry(client, "https://kept.example.com/feed"), feedWithEntry(client, "https://dropped.example.com/feed")
	follow(client, alice, kept)
	unfollow(t, client, follow(client, bob, kept))
	unfollow(t, client, follow(client, alice, dropped))

	marked := sweepStart.Add(time.Hour)
	sweepAt(t, client, marked)
	sweepAt(t, client, marked.Add(syncengine.FeedSweepGrace-time.Second))
	client.AssertDatabaseHas("feeds", db.Values{"id": dropped.ID})
	client.AssertDatabaseHas("feed_entries", db.Values{"feed_id": dropped.ID})

	sweepAt(t, client, marked.Add(syncengine.FeedSweepGrace))
	client.AssertDatabaseMissing("feeds", db.Values{"id": dropped.ID})
	client.AssertDatabaseMissing("feed_entries", db.Values{"feed_id": dropped.ID})
	client.AssertDatabaseHas("feeds", db.Values{"id": kept.ID, "orphaned_at": nil})
	client.AssertDatabaseHas("feed_entries", db.Values{"feed_id": kept.ID})
}

func TestTheSweepGraceRestartsWhenAFeedIsFollowedAgain(t *testing.T) {
	client := tests.New(t).TravelTo(sweepStart)
	alice := client.Create(factories.User)
	feed := feedWithEntry(client, "https://returning.example.com/feed")
	sweepAt(t, client, sweepStart)

	sub := follow(client, alice, feed)
	sweepAt(t, client, sweepStart.Add(syncengine.FeedSweepGrace))
	client.AssertDatabaseHas("feeds", db.Values{"id": feed.ID, "orphaned_at": nil})
	unfollow(t, client, sub)

	left := sweepStart.Add(syncengine.FeedSweepGrace + time.Hour)
	sweepAt(t, client, left)
	sweepAt(t, client, left.Add(syncengine.FeedSweepGrace-time.Second))
	client.AssertDatabaseHas("feeds", db.Values{"id": feed.ID})
	sweepAt(t, client, left.Add(syncengine.FeedSweepGrace))
	client.AssertDatabaseMissing("feeds", db.Values{"id": feed.ID})
}

func TestTheSweepCannotDeleteAFeedASubscribeJustAdopted(t *testing.T) {
	client := tests.New(t).TravelTo(sweepStart)
	alice := client.Create(factories.User)
	feed := feedWithEntry(client, "https://raced.example.com/feed")
	sweepAt(t, client, sweepStart)

	late := sweepStart.Add(3 * syncengine.FeedSweepGrace)
	client.TravelTo(late)
	if _, err := db.Table("feeds").WhereEq("id", feed.ID).Update(client.Context(), db.Values{"orphaned_at": nil, "updated_at": late}); err != nil {
		t.Fatal(err)
	}
	sweepAt(t, client, late)
	follow(client, alice, feed)
	client.AssertDatabaseHas("feeds", db.Values{"id": feed.ID})
}

func TestTheSweepKeepsAFeedWhileOneOfItsEntriesIsSaved(t *testing.T) {
	client := tests.New(t).TravelTo(sweepStart)
	alice := client.Create(factories.User)
	feed := feedWithEntry(client, "https://saved.example.com/feed")
	save := client.Create(factories.Save.For("user", &alice), func(s *models.Save) { s.ItemURL = "https://saved.example.com/feed/post" })

	sweepAt(t, client, sweepStart)
	sweepAt(t, client, sweepStart.Add(2*syncengine.FeedSweepGrace))
	client.AssertDatabaseHas("feed_entries", db.Values{"feed_id": feed.ID})

	if _, err := db.Table("saves").WhereEq("id", save.ID).Delete(client.Context()); err != nil {
		t.Fatal(err)
	}
	sweepAt(t, client, sweepStart.Add(2*syncengine.FeedSweepGrace))
	client.AssertDatabaseMissing("feeds", db.Values{"id": feed.ID})
}

func webSource(t *testing.T, client *laraveltest.Client, creator models.User, id string, offeredAt time.Time) {
	t.Helper()
	source := models.WebSource{
		ID:              id,
		ListingKey:      id + ".example.com/",
		ListingURL:      "https://" + id + ".example.com/",
		SiteURL:         "https://" + id + ".example.com/",
		Recipe:          db.NewJSON(json.RawMessage(`{}`)),
		Health:          models.WebSourceOK,
		CreatedByUserID: creator.ID,
		SetupAt:         offeredAt,
		SetupHealth:     models.WebSourceOK,
		SetupTriedAt:    offeredAt,
		OfferedAt:       &offeredAt,
	}
	if err := model.Create(client.Context(), &source); err != nil {
		t.Fatal(err)
	}
}

func TestTheSweepDeletesWebSourcesNobodyFollowsOrWasOfferedDuringTheGrace(t *testing.T) {
	client := tests.New(t).TravelTo(sweepStart)
	alice := client.Create(factories.User)
	const prefix = "https://app.example.com/web/"
	for _, id := range []string{"followed", "unfollowed", "previewed", "reoffered"} {
		webSource(t, client, alice, id, sweepStart)
	}
	follow(client, alice, feedWithEntry(client, prefix+"followed"))
	unfollow(t, client, follow(client, alice, feedWithEntry(client, prefix+"unfollowed")))

	sweepAt(t, client, sweepStart)
	if _, err := db.Table("web_sources").WhereEq("id", "reoffered").Update(client.Context(), db.Values{"offered_at": sweepStart.Add(syncengine.FeedSweepGrace - time.Hour)}); err != nil {
		t.Fatal(err)
	}
	sweepAt(t, client, sweepStart.Add(syncengine.FeedSweepGrace))

	for id, want := range map[string]bool{"followed": true, "unfollowed": false, "previewed": false, "reoffered": true} {
		exists, err := db.Table("web_sources").WhereEq("id", id).Exists(client.Context())
		if err != nil {
			t.Fatal(err)
		}
		if exists != want {
			t.Errorf("web source %s exists = %v, want %v", id, exists, want)
		}
	}
}

func TestTheSweepKeepsAWebSourceFollowedUnderEitherPathOrAnotherOrigin(t *testing.T) {
	client := tests.New(t).TravelTo(sweepStart)
	alice := client.Create(factories.User)
	webSource(t, client, alice, "moved", sweepStart)
	webSource(t, client, alice, "current", sweepStart)
	follow(client, alice, catalogFeed(client, "https://old-app.example.com/web/moved"))
	follow(client, alice, catalogFeed(client, "https://app.example.com/feed/current"))

	sweepAt(t, client, sweepStart.Add(2*syncengine.FeedSweepGrace))

	client.AssertDatabaseHas("web_sources", db.Values{"id": "moved"})
	client.AssertDatabaseHas("web_sources", db.Values{"id": "current"})
}
