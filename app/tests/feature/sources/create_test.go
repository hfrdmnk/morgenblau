package sources_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/eventtest"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/events"
	"app/lexicon"
	"app/models"
	"app/standardfeed"
	"app/tests"
)

const exampleFeed = "https://feeds.example.com/feed.xml"

func subscribe(t *testing.T) (routeEnv, models.User) {
	t.Helper()
	client := tests.New(t, laraveltest.Env(map[string]string{"APP_URL": "https://app.example.com"}))
	dispatched := eventtest.New(client, eventtest.Only(events.ReaderNeedsSync{}, events.FeedNeedsFetch{}))
	reader, user, pds := tests.SignIn(t, client)
	return routeEnv{client: client, reader: reader, pds: pds, events: dispatched}, user
}

func TestAddingAFeedCommitsMirrorsAndStartsAFetchRun(t *testing.T) {
	env, user := subscribe(t)

	res := follow(t, env.reader, http.MethodPost, "/sources", map[string]any{"feedUrl": exampleFeed, "title": "Example", "siteUrl": "https://feeds.example.com"})

	res.AssertInertia("Sources/Index")
	rkey := res.Flash[string]("subscribed.rkey")
	run := res.Flash[string]("subscribed.fetchRun")
	if rkey == "" || run == "" {
		t.Fatalf("flash = %v, want the created record and its fetch run", res.Body)
	}
	commits := env.pds.Commits()
	if len(commits) != 1 || commits[0].Method != "com.atproto.repo.createRecord" {
		t.Fatalf("commits = %+v, want one createRecord", commits)
	}
	record := env.pds.Records(lexicon.Subscription)[rkey]
	source, _ := record["source"].(map[string]any)
	if source["$type"] != lexicon.SourceRSS || source["feedUrl"] != exampleFeed || source["siteUrl"] != "https://feeds.example.com" || record["title"] != "Example" {
		t.Errorf("record = %v", record)
	}
	if _, flat := record["feedUrl"]; flat {
		t.Errorf("record carries a flat feedUrl: %v", record)
	}
	env.client.AssertDatabaseHas("subscriptions", db.Values{"user_id": user.ID, "rkey": rkey, "kind": "rss", "title": "Example"})
	env.client.AssertDatabaseHas("feeds", db.Values{"feed_url": exampleFeed, "site_url": "https://feeds.example.com"})
	env.client.AssertDatabaseHas("sync_runs", db.Values{"id": run, "user_id": user.ID, "kind": models.SyncRunFetchFeed, "status": "pending"})
	env.events.AssertDispatched(func(e events.FeedNeedsFetch) bool { return e.UserID == user.ID && e.RunID == run && e.FeedID != 0 })
}

func TestAddingAFeedAlreadyFollowedReturnsTheExistingSubscription(t *testing.T) {
	env, user := subscribe(t)
	existing := seedFeed(t, env.client, user, env.pds, "3laold", exampleFeed)

	res := follow(t, env.reader, http.MethodPost, "/sources", map[string]any{"feedUrl": exampleFeed, "title": "NewName"})

	if got := res.Flash[string]("subscribed.rkey"); got != existing.Rkey {
		t.Errorf("rkey = %q, want %q", got, existing.Rkey)
	}
	res.AssertFlashMissing("subscribed.fetchRun")
	if len(env.pds.Commits()) != 0 {
		t.Errorf("commits = %v, want none for a feed already followed", env.pds.Commits())
	}
	env.events.AssertNotDispatched(func(events.FeedNeedsFetch) bool { return true })
}

func TestAddingAGeneratedFeedDedupesAcrossItsURLs(t *testing.T) {
	env, user := subscribe(t)
	seedFeed(t, env.client, user, env.pds, "3laold", "https://app.example.com/web/abc")

	res := follow(t, env.reader, http.MethodPost, "/sources", map[string]any{"feedUrl": "https://app.example.com/feed/abc", "title": "Example Publication"})

	if got := res.Flash[string]("subscribed.rkey"); got != "3laold" {
		t.Errorf("rkey = %q, want the existing /web/ subscription", got)
	}
	if len(env.pds.Commits()) != 0 {
		t.Errorf("commits = %v, want none", env.pds.Commits())
	}
}

func TestAddingASourceValidatesBeforeTheCommit(t *testing.T) {
	cases := []struct {
		name  string
		body  map[string]any
		field string
	}{
		{name: "empty body", body: map[string]any{}, field: "feedUrl"},
		{name: "missing feed URL", body: map[string]any{"title": "Example"}, field: "feedUrl"},
		{name: "both feedUrl and publication", body: map[string]any{"feedUrl": exampleFeed, "publication": publication}, field: "publication"},
		{name: "publication not an at-uri", body: map[string]any{"publication": "https://not-an-at-uri.example.com"}, field: "publication"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env, _ := subscribe(t)

			tests.AssertRedirectedBackWithError(t, send(t, env.reader, http.MethodPost, "/sources", tc.body), tc.field, "")

			if len(env.pds.Commits()) != 0 {
				t.Errorf("commits = %v, want none", env.pds.Commits())
			}
			env.client.AssertDatabaseCount("subscriptions", 0)
		})
	}
}

func TestAddingTheOtherKindForAFollowedSiteIsRefusedBeforeThePDS(t *testing.T) {
	cases := []struct {
		name string
		seed func(env routeEnv, user models.User)
		body map[string]any
	}{
		{
			name: "rss feed for a site followed as a publication",
			seed: func(env routeEnv, user models.User) {
				site := "https://blog.example.com"
				seedPublication(t, env.client, user, env.pds, &site)
			},
			body: map[string]any{"feedUrl": "https://blog.example.com/feed.xml", "title": "Example Blog", "siteUrl": "https://www.blog.example.com/"},
		},
		{
			name: "publication for a site followed as an rss feed",
			seed: func(env routeEnv, user models.User) {
				seedFeedAt(t, env.client, user, env.pds, "3feed", "https://blog.example.com/feed.xml", "https://blog.example.com/")
			},
			body: map[string]any{"publication": publication, "siteUrl": "https://blog.example.com"},
		},
		{
			name: "publication for a site whose rss feed declares no site link",
			seed: func(env routeEnv, user models.User) {
				seedFeedAt(t, env.client, user, env.pds, "3feed", "https://blog.example.com/feed.xml", "")
			},
			body: map[string]any{"publication": publication, "siteUrl": "https://blog.example.com"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env, user := subscribe(t)
			tc.seed(env, user)
			before := len(env.pds.Commits())

			tests.AssertRedirectedBackWithError(t, send(t, env.reader, http.MethodPost, "/sources", tc.body), "subscription", "Pick either the RSS feed or the ATProto publication for a site, not both")

			if len(env.pds.Commits()) != before {
				t.Errorf("commits = %v, want none", env.pds.Commits())
			}
			env.client.AssertDatabaseCount("subscriptions", 1)
			env.events.AssertNotDispatched(func(events.FeedNeedsFetch) bool { return true })
		})
	}
}

func TestASecondFeedForTheSameSiteIsAllowed(t *testing.T) {
	env, user := subscribe(t)
	seedFeed(t, env.client, user, env.pds, "3feed", "https://blog.example.com/feed.xml")

	tests.AssertRedirectedBackWithoutErrors(t, send(t, env.reader, http.MethodPost, "/sources", map[string]any{"feedUrl": "https://blog.example.com/comments.xml", "siteUrl": "https://feeds.example.com"}))

	if len(env.pds.Commits()) != 1 {
		t.Errorf("commits = %v, want the second feed created", env.pds.Commits())
	}
}

func TestAddingAPublicationWithDefaultsWritesOnlyTheExistenceRecord(t *testing.T) {
	env, user := subscribe(t)

	res := follow(t, env.reader, http.MethodPost, "/sources", map[string]any{"publication": publication, "siteUrl": "https://blog.example.com"})

	commits := env.pds.Commits()
	if len(commits) != 1 || commits[0].Method != "com.atproto.repo.applyWrites" || len(commits[0].Writes) != 1 || commits[0].Writes[0].Collection != standardfeed.CollectionSubscription {
		t.Fatalf("commits = %+v, want one existence write and no sidecar, since the picker customized nothing", commits)
	}
	record := commits[0].Writes[0].Record
	if record["publication"] != publication || record["createdAt"] == nil || record["source"] != nil {
		t.Errorf("existence record = %v", record)
	}
	rkey := res.Flash[string]("subscribed.rkey")
	if rkey != commits[0].Writes[0].Rkey {
		t.Errorf("rkey = %q, want the existence record %q", rkey, commits[0].Writes[0].Rkey)
	}
	env.client.AssertDatabaseHas("feeds", db.Values{"feed_url": publication, "kind": "standardfeed", "site_url": "https://blog.example.com", "title": nil})
	env.client.AssertDatabaseHas("subscriptions", db.Values{"user_id": user.ID, "rkey": rkey, "kind": "standardfeed", "sidecar_rkey": nil})
	env.events.AssertDispatchedTimes[events.FeedNeedsFetch](1)
}

func TestAddingACustomizedPublicationWritesTheExistenceRecordAndSidecarInOneCommit(t *testing.T) {
	env, user := subscribe(t)

	tests.AssertRedirectedBackWithoutErrors(t, send(t, env.reader, http.MethodPost, "/sources", map[string]any{"publication": publication, "title": "My Name", "primary": true, "tags": []string{"News"}}))

	commits := env.pds.Commits()
	if len(commits) != 1 || commits[0].Method != "com.atproto.repo.applyWrites" || len(commits[0].Writes) != 2 {
		t.Fatalf("commits = %+v, want one applyWrites with the existence record and sidecar", commits)
	}
	existence, sidecar := commits[0].Writes[0], commits[0].Writes[1]
	if existence.Collection != standardfeed.CollectionSubscription {
		existence, sidecar = sidecar, existence
	}
	if existence.Collection != standardfeed.CollectionSubscription || sidecar.Collection != lexicon.Subscription {
		t.Fatalf("writes = %+v, want the standard record and its sidecar", commits[0].Writes)
	}
	source, _ := sidecar.Record["source"].(map[string]any)
	if source["$type"] != lexicon.SourceStandard || source["publication"] != publication || sidecar.Record["title"] != "My Name" || sidecar.Record["primary"] != true {
		t.Errorf("sidecar = %v", sidecar.Record)
	}
	if tags, _ := sidecar.Record["tags"].([]any); len(tags) != 1 || tags[0] != "News" {
		t.Errorf("sidecar tags = %v", sidecar.Record["tags"])
	}
	env.client.AssertDatabaseHas("subscriptions", db.Values{"user_id": user.ID, "rkey": existence.Rkey, "sidecar_rkey": sidecar.Rkey, "title": "My Name", "is_primary": true})
}

func TestAddingACustomizedPublicationAdoptsABareExistenceRecord(t *testing.T) {
	env, user := subscribe(t)
	env.pds.Put(standardfeed.CollectionSubscription, "3old", map[string]any{"publication": publication, "createdAt": seededAt})

	tests.AssertRedirectedBackWithoutErrors(t, send(t, env.reader, http.MethodPost, "/sources", map[string]any{"publication": publication, "title": "My Name", "primary": true, "tags": []string{"News"}}))

	commits := env.pds.Commits()
	if len(commits) != 1 || len(commits[0].Writes) != 1 || commits[0].Writes[0].Collection != lexicon.Subscription || commits[0].Writes[0].Record["title"] != "My Name" {
		t.Fatalf("commits = %+v, want only a sidecar create for the existing bare subscription", commits)
	}
	env.client.AssertDatabaseHas("subscriptions", db.Values{"user_id": user.ID, "rkey": "3old", "sidecar_rkey": commits[0].Writes[0].Rkey, "title": "My Name"})
}

func TestAddingACustomizedPublicationAdoptsAPriorPair(t *testing.T) {
	env, user := subscribe(t)
	env.pds.Put(standardfeed.CollectionSubscription, "3old", map[string]any{"publication": publication, "createdAt": seededAt})
	env.pds.Put(lexicon.Subscription, "3side", map[string]any{
		"source":    map[string]any{"$type": lexicon.SourceStandard, "publication": publication},
		"createdAt": seededAt, "title": "My Name", "primary": true, "tags": []any{"News"},
	})

	tests.AssertRedirectedBackWithoutErrors(t, send(t, env.reader, http.MethodPost, "/sources", map[string]any{"publication": publication, "title": "My Name", "primary": true, "tags": []string{"News"}}))

	if len(env.pds.Commits()) != 0 {
		t.Errorf("commits = %+v, want none when adopting the existing pair", env.pds.Commits())
	}
	env.client.AssertDatabaseHas("subscriptions", db.Values{"user_id": user.ID, "rkey": "3old", "sidecar_rkey": "3side", "title": "My Name", "is_primary": true})
}

func TestAFailedAtomicPublicationWriteLeavesNoBareRecord(t *testing.T) {
	env, _ := subscribe(t)
	env.pds.FailCommits(true)

	res := send(t, env.reader, http.MethodPost, "/sources", map[string]any{"publication": publication, "title": "My Name"})

	tests.AssertRedirectedBack(t, res)
	if len(tests.SessionErrors(res)) == 0 {
		t.Fatal("want a reported failure")
	}
	if len(env.pds.Records(standardfeed.CollectionSubscription)) != 0 || len(env.pds.Records(lexicon.Subscription)) != 0 {
		t.Errorf("PDS holds records after a failed atomic write")
	}
	env.client.AssertDatabaseCount("subscriptions", 0)
	env.events.AssertNotDispatched(func(events.FeedNeedsFetch) bool { return true })
}

func TestAddingAPublicationWithoutTheStandardScopeAsksToSignInAgain(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	pds := tests.NewPDS(t)
	pds.Install(client)
	reader := signInWithScopes(t, client, pds, user, []string{"atproto"})

	tests.AssertRedirectedBackWithError(t, send(t, reader, http.MethodPost, "/sources", map[string]any{"publication": publication}), "reauth_required", "sign in again to enable ATProto subscriptions")

	if len(pds.Commits()) != 0 {
		t.Errorf("commits = %v, want none on a stale scope", pds.Commits())
	}
}

func TestAddingAPublicationAlreadyFollowedIsIdempotent(t *testing.T) {
	env, user := subscribe(t)
	seedPublication(t, env.client, user, env.pds, nil)
	before := len(env.pds.Commits())

	res := follow(t, env.reader, http.MethodPost, "/sources", map[string]any{"publication": publication})

	if got := res.Flash[string]("subscribed.rkey"); got != "3std" {
		t.Errorf("rkey = %q, want 3std", got)
	}
	if len(env.pds.Commits()) != before {
		t.Errorf("commits = %v, want none", env.pds.Commits())
	}
}

func TestPrimaryAndTagsArePersistedEverywhere(t *testing.T) {
	env, user := subscribe(t)

	res := follow(t, env.reader, http.MethodPost, "/sources", map[string]any{"feedUrl": exampleFeed, "title": "Example", "primary": true, "tags": []string{"News", "Tech"}})

	record := env.pds.Records(lexicon.Subscription)[res.Flash[string]("subscribed.rkey")]
	if record["primary"] != true {
		t.Errorf("record primary = %v", record["primary"])
	}
	if tags, _ := record["tags"].([]any); len(tags) != 2 || tags[0] != "News" || tags[1] != "Tech" {
		t.Errorf("record tags = %v", record["tags"])
	}
	sub := subscriptionOf(t, env.client, user)
	if !sub.IsPrimary || !slices.Equal(sub.Tags.V, []string{"News", "Tech"}) {
		t.Errorf("row = %+v", sub)
	}
}

func TestDefaultsOmitPrimaryAndTagsFromTheRecord(t *testing.T) {
	env, _ := subscribe(t)

	res := follow(t, env.reader, http.MethodPost, "/sources", map[string]any{"feedUrl": exampleFeed, "title": "Example"})

	record := env.pds.Records(lexicon.Subscription)[res.Flash[string]("subscribed.rkey")]
	if _, ok := record["primary"]; ok {
		t.Errorf("record carries primary: %v", record)
	}
	if _, ok := record["tags"]; ok {
		t.Errorf("record carries tags: %v", record)
	}
}

func TestTagsAreNormalizedBeforeTheCommit(t *testing.T) {
	env, user := subscribe(t)
	tags := []string{" News ", "news", "", "  ", "Tech", "TECH", strings.Repeat("x", 65), "a", "b", "c", "d", "e", "f", "g", "h"}

	tests.AssertRedirectedBackWithoutErrors(t, send(t, env.reader, http.MethodPost, "/sources", map[string]any{"feedUrl": exampleFeed, "tags": tags}))

	sub := subscriptionOf(t, env.client, user)
	if want := []string{"News", "Tech", "a", "b", "c", "d", "e", "f", "g", "h"}; !slices.Equal(sub.Tags.V, want) {
		t.Errorf("tags = %v, want %v", sub.Tags.V, want)
	}
}

func TestAnInvalidRecordIsRefusedBeforeTheCommit(t *testing.T) {
	cases := map[string]map[string]any{
		"rss feed":    {"feedUrl": exampleFeed, "title": strings.Repeat("x", 200)},
		"publication": {"publication": publication, "title": strings.Repeat("a", 129)},
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			env, _ := subscribe(t)

			tests.AssertRedirectedBackWithError(t, send(t, env.reader, http.MethodPost, "/sources", body), "invalid_record", "")

			if len(env.pds.Commits()) != 0 {
				t.Errorf("commits = %v, want none", env.pds.Commits())
			}
			env.events.AssertNotDispatched(func(events.FeedNeedsFetch) bool { return true })
		})
	}
}

func TestAddingAnHTTPFeedFollowsItsHTTPSURLWhenThatServesTheFeed(t *testing.T) {
	for name, tc := range map[string]struct {
		servesHTTPS bool
		want        string
	}{
		"https serves the feed": {true, "https://feeds.example.com/plain.xml"},
		"http only":             {false, "http://feeds.example.com/plain.xml"},
	} {
		t.Run(name, func(t *testing.T) {
			env, user := subscribe(t)
			if tc.servesHTTPS {
				tests.ServeFeeds(env.client, "https://feeds.example.com/plain.xml")
			} else {
				tests.ServeFeeds(env.client)
			}

			res := follow(t, env.reader, http.MethodPost, "/sources", map[string]any{"feedUrl": "http://feeds.example.com/plain.xml"})

			record := env.pds.Records(lexicon.Subscription)[res.Flash[string]("subscribed.rkey")]
			if source, _ := record["source"].(map[string]any); source["feedUrl"] != tc.want {
				t.Errorf("record feedUrl = %v, want %s", source["feedUrl"], tc.want)
			}
			env.client.AssertDatabaseHas("feeds", db.Values{"feed_url": tc.want})
			if sub := subscriptionOf(t, env.client, user); sub.Rkey == "" {
				t.Error("no subscription mirrored")
			}
		})
	}
}
