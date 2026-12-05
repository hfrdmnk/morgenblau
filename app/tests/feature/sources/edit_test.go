package sources_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/db"

	"app/database/factories"
	"app/events"
	"app/lexicon"
	"app/models"
	"app/standardfeed"
	"app/tests"
)

func titled(title string) func(*models.Subscription) {
	return func(s *models.Subscription) { s.Title = &title }
}

func TestEditingNothingCommitsNothing(t *testing.T) {
	env, user := subscribe(t)
	seedFeed(t, env.client, user, env.pds, "3la", exampleFeed)

	tests.AssertRedirectedBackWithoutErrors(t, send(t, env.reader, http.MethodPatch, "/sources/3la", map[string]any{}))

	if len(env.pds.Commits()) != 0 {
		t.Errorf("commits = %v, want none", env.pds.Commits())
	}
}

func TestEditingAnotherReadersSourceIsNotFound(t *testing.T) {
	env, _ := subscribe(t)
	other := env.client.Create(factories.User)
	seedFeed(t, env.client, other, env.pds, "3la", exampleFeed)

	tests.AssertRedirectedBackWithError(t, send(t, env.reader, http.MethodPatch, "/sources/3la", map[string]any{"title": "new"}), "not_found", "")

	if len(env.pds.Commits()) != 0 {
		t.Errorf("commits = %v, want none", env.pds.Commits())
	}
}

func TestABlankTitleClearsTheCustomTitle(t *testing.T) {
	env, user := subscribe(t)
	seedFeed(t, env.client, user, env.pds, "3la", exampleFeed, titled("Old Title"))

	tests.AssertRedirectedBackWithoutErrors(t, send(t, env.reader, http.MethodPatch, "/sources/3la", map[string]any{"title": " \t "}))

	if _, ok := env.pds.Records(lexicon.Subscription)["3la"]["title"]; ok {
		t.Errorf("record = %v, want the title cleared", env.pds.Records(lexicon.Subscription)["3la"])
	}
	env.client.AssertDatabaseHas("subscriptions", db.Values{"rkey": "3la", "title": nil})
}

func TestEditingTheTitleRewritesTheRecordWithItsSiteURL(t *testing.T) {
	env, user := subscribe(t)
	seedFeed(t, env.client, user, env.pds, "3la", exampleFeed, titled("Old Title"))

	tests.AssertRedirectedBackWithoutErrors(t, send(t, env.reader, http.MethodPatch, "/sources/3la", map[string]any{"title": "New Title"}))

	commits := env.pds.Commits()
	if len(commits) != 1 || commits[0].Method != "com.atproto.repo.putRecord" {
		t.Fatalf("commits = %+v, want one putRecord", commits)
	}
	record := env.pds.Records(lexicon.Subscription)["3la"]
	source, _ := record["source"].(map[string]any)
	if record["title"] != "New Title" || source["siteUrl"] != "https://feeds.example.com" {
		t.Errorf("record = %v; putRecord replaces the whole record, so the feed's site URL must be re-attached", record)
	}
	env.client.AssertDatabaseHas("subscriptions", db.Values{"rkey": "3la", "title": "New Title"})
}

func TestEditingPrimaryAndTags(t *testing.T) {
	env, user := subscribe(t)
	seedFeed(t, env.client, user, env.pds, "3la", exampleFeed, func(s *models.Subscription) {
		s.IsPrimary, s.Tags = true, db.NewJSON([]string{"News"})
	})

	tests.AssertRedirectedBackWithoutErrors(t, send(t, env.reader, http.MethodPatch, "/sources/3la", map[string]any{"primary": false, "tags": []string{"Tech", "Design"}}))

	record := env.pds.Records(lexicon.Subscription)["3la"]
	if _, ok := record["primary"]; ok {
		t.Errorf("record = %v, want primary omitted when false", record)
	}
	if tags, _ := record["tags"].([]any); len(tags) != 2 || tags[0] != "Tech" {
		t.Errorf("record tags = %v", record["tags"])
	}
	sub := subscriptionOf(t, env.client, user)
	if sub.IsPrimary || !slices.Equal(sub.Tags.V, []string{"Tech", "Design"}) {
		t.Errorf("row = %+v", sub)
	}
}

func TestMarkingPrimaryWritesItToTheRecord(t *testing.T) {
	env, user := subscribe(t)
	seedFeed(t, env.client, user, env.pds, "3la", exampleFeed)

	tests.AssertRedirectedBackWithoutErrors(t, send(t, env.reader, http.MethodPatch, "/sources/3la", map[string]any{"primary": true}))

	if env.pds.Records(lexicon.Subscription)["3la"]["primary"] != true {
		t.Errorf("record = %v", env.pds.Records(lexicon.Subscription)["3la"])
	}
}

func TestTheSamePrimaryAndTagsCommitNothing(t *testing.T) {
	env, user := subscribe(t)
	seedFeed(t, env.client, user, env.pds, "3la", exampleFeed, func(s *models.Subscription) {
		s.IsPrimary, s.Tags = true, db.NewJSON([]string{"News", "Tech"})
	})

	tests.AssertRedirectedBackWithoutErrors(t, send(t, env.reader, http.MethodPatch, "/sources/3la", map[string]any{"primary": true, "tags": []string{"News", "Tech"}}))

	if len(env.pds.Commits()) != 0 {
		t.Errorf("commits = %v, want none", env.pds.Commits())
	}
}

func TestAPublicationsFeedURLCannotChange(t *testing.T) {
	env, user := subscribe(t)
	seedPublication(t, env.client, user, env.pds, nil)
	before := len(env.pds.Commits())

	tests.AssertRedirectedBackWithError(t, send(t, env.reader, http.MethodPatch, "/sources/3std", map[string]any{"feedUrl": exampleFeed}), "feedUrl", "feed URL cannot be changed for a publication source")

	if len(env.pds.Commits()) != before {
		t.Errorf("commits = %v, want none", env.pds.Commits())
	}
}

func TestTheFirstPublicationEditCreatesASidecarWithoutTheStandardWriteScope(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	pds := tests.NewPDS(t)
	pds.Install(client)
	reader := signInWithScopes(t, client, pds, user, []string{"atproto"})
	seedPublication(t, client, user, pds, nil, func(s *models.Subscription) { s.SidecarRkey = nil })

	tests.AssertRedirectedBackWithoutErrors(t, send(t, reader, http.MethodPatch, "/sources/3std", map[string]any{"title": "Custom"}))

	commits := pds.Commits()
	if len(commits) != 1 || len(commits[0].Writes) != 1 || commits[0].Writes[0].Action != "create" || commits[0].Writes[0].Collection != lexicon.Subscription {
		t.Fatalf("commits = %+v, want one sidecar create", commits)
	}
	sidecar := commits[0].Writes[0]
	source, _ := sidecar.Record["source"].(map[string]any)
	if source["$type"] != lexicon.SourceStandard || source["publication"] != publication || sidecar.Record["title"] != "Custom" {
		t.Errorf("sidecar = %v", sidecar.Record)
	}
	client.AssertDatabaseHas("subscriptions", db.Values{"rkey": "3std", "at_uri": "at://" + user.DID + "/" + standardfeed.CollectionSubscription + "/3std", "sidecar_rkey": sidecar.Rkey, "kind": "standardfeed", "title": "Custom"})
}

func TestALaterPublicationEditPutsTheExistingSidecar(t *testing.T) {
	env, user := subscribe(t)
	seedPublication(t, env.client, user, env.pds, nil)

	tests.AssertRedirectedBackWithoutErrors(t, send(t, env.reader, http.MethodPatch, "/sources/3std", map[string]any{"title": "Custom"}))

	commits := env.pds.Commits()
	if len(commits) != 1 || commits[0].Method != "com.atproto.repo.putRecord" {
		t.Fatalf("commits = %+v, want one put of the existing sidecar", commits)
	}
	if env.pds.Records(lexicon.Subscription)["3side"]["title"] != "Custom" {
		t.Errorf("sidecar = %v", env.pds.Records(lexicon.Subscription)["3side"])
	}
	env.client.AssertDatabaseHas("subscriptions", db.Values{"rkey": "3std", "sidecar_rkey": "3side", "title": "Custom"})
}

func TestRepointingAFeedKeepsItsMetadataAndStartsAFetchRun(t *testing.T) {
	const channel = "https://www.youtube.com/feeds/videos.xml?channel_id=UCabc"
	const playlist = "https://www.youtube.com/feeds/videos.xml?playlist_id=UULFabc"
	env, user := subscribe(t)
	seedFeed(t, env.client, user, env.pds, "3la", channel, titled("Some Channel"), func(s *models.Subscription) {
		s.IsPrimary, s.Tags = true, db.NewJSON([]string{"Tech"})
	})

	tests.AssertRedirectedBackWithoutErrors(t, send(t, env.reader, http.MethodPatch, "/sources/3la", map[string]any{"feedUrl": playlist}))

	source, _ := env.pds.Records(lexicon.Subscription)["3la"]["source"].(map[string]any)
	if source["$type"] != lexicon.SourceRSS || source["feedUrl"] != playlist {
		t.Errorf("source = %v", source)
	}
	sub := subscriptionOf(t, env.client, user)
	feedURL, err := db.SelectOne[string](env.client.Context(), `SELECT feed_url FROM feeds WHERE id = ?`, sub.FeedID)
	if err != nil {
		t.Fatal(err)
	}
	if feedURL != playlist || sub.Rkey != "3la" || *sub.Title != "Some Channel" || !sub.IsPrimary {
		t.Errorf("row = %+v on %s, want the same record re-pointed with its metadata", sub, feedURL)
	}
	env.events.AssertDispatched(func(e events.FeedNeedsFetch) bool { return e.FeedID == sub.FeedID && e.RunID != "" })
	env.client.AssertDatabaseHas("sync_runs", db.Values{"feed_id": sub.FeedID, "kind": models.SyncRunFetchFeed})
}

func TestTheShortsToggleKeepsTheChannelHandle(t *testing.T) {
	const channel = "https://www.youtube.com/feeds/videos.xml?channel_id=UCabcdefghijklmnopqrstuv"
	const longForm = "https://www.youtube.com/feeds/videos.xml?playlist_id=UULFabcdefghijklmnopqrstuv"
	const handle = "https://www.youtube.com/@example"
	env, user := subscribe(t)
	seedFeedAt(t, env.client, user, env.pds, "3la", channel, handle)

	tests.AssertRedirectedBackWithoutErrors(t, send(t, env.reader, http.MethodPatch, "/sources/3la", map[string]any{"feedUrl": longForm}))

	if source, _ := env.pds.Records(lexicon.Subscription)["3la"]["source"].(map[string]any); source["siteUrl"] != handle {
		t.Errorf("source = %v, want siteUrl %s", source, handle)
	}
	env.client.AssertDatabaseHas("feeds", db.Values{"feed_url": longForm, "site_url": handle})
}

func TestAnInvalidFeedURLIsRefused(t *testing.T) {
	for name, candidate := range map[string]string{
		"not a url":       "not a url",
		"javascript":      "javascript:alert(1)",
		"scheme only":     "https://",
		"relative":        "/feeds/videos.xml",
		"unsupported ftp": "ftp://feeds.example.com/feed.xml",
	} {
		t.Run(name, func(t *testing.T) {
			env, user := subscribe(t)
			seedFeed(t, env.client, user, env.pds, "3la", exampleFeed)

			tests.AssertRedirectedBackWithError(t, send(t, env.reader, http.MethodPatch, "/sources/3la", map[string]any{"feedUrl": candidate}), "feedUrl", "invalid feed URL")

			if len(env.pds.Commits()) != 0 {
				t.Errorf("commits = %v, want none", env.pds.Commits())
			}
			env.client.AssertDatabaseCount("feeds", 1)
			env.events.AssertNotDispatched(func(events.FeedNeedsFetch) bool { return true })
		})
	}
}

func TestAnUnchangedFeedURLCommitsNothing(t *testing.T) {
	env, user := subscribe(t)
	seedFeed(t, env.client, user, env.pds, "3la", exampleFeed)

	tests.AssertRedirectedBackWithoutErrors(t, send(t, env.reader, http.MethodPatch, "/sources/3la", map[string]any{"feedUrl": exampleFeed}))

	if len(env.pds.Commits()) != 0 {
		t.Errorf("commits = %v, want none", env.pds.Commits())
	}
	env.events.AssertNotDispatched(func(events.FeedNeedsFetch) bool { return true })
}

func TestRepointingOntoAFeedAlreadyFollowedIsRefused(t *testing.T) {
	const channel = "https://www.youtube.com/feeds/videos.xml?channel_id=UCabc"
	const playlist = "https://www.youtube.com/feeds/videos.xml?playlist_id=UULFabc"
	env, user := subscribe(t)
	seedFeed(t, env.client, user, env.pds, "3la", channel)
	seedFeed(t, env.client, user, env.pds, "3other", playlist)

	tests.AssertRedirectedBackWithError(t, send(t, env.reader, http.MethodPatch, "/sources/3la", map[string]any{"feedUrl": playlist}), "feedUrl", "already subscribed to that feed")

	if len(env.pds.Commits()) != 0 {
		t.Errorf("commits = %v, want none", env.pds.Commits())
	}
}

func TestRepointingOntoASiteFollowedAsAPublicationIsRefused(t *testing.T) {
	env, user := subscribe(t)
	seedFeedAt(t, env.client, user, env.pds, "3la", "https://old.example.com/feed.xml", "https://old.example.com")
	site := "https://blog.example.com"
	seedPublication(t, env.client, user, env.pds, &site)
	env.client.Create(factories.Feed, func(f *models.Feed) { f.FeedURL, f.SiteURL = "https://blog.example.com/feed.xml", &site })
	before := len(env.pds.Commits())

	res := send(t, env.reader, http.MethodPatch, "/sources/3la", map[string]any{"feedUrl": "https://blog.example.com/feed.xml"})

	tests.AssertRedirectedBackWithError(t, res, "subscription", "")
	if !strings.Contains(tests.SessionErrors(res)["subscription"][0], "not both") {
		t.Errorf("errors = %v", tests.SessionErrors(res))
	}
	if len(env.pds.Commits()) != before {
		t.Errorf("commits = %v, want none", env.pds.Commits())
	}
}

func TestAnOverlongTitleIsRefusedBeforeThePDS(t *testing.T) {
	env, user := subscribe(t)
	seedFeed(t, env.client, user, env.pds, "3la", exampleFeed)

	tests.AssertRedirectedBackWithError(t, send(t, env.reader, http.MethodPatch, "/sources/3la", map[string]any{"title": strings.Repeat("x", 200)}), "invalid_record", "")

	if len(env.pds.Commits()) != 0 {
		t.Errorf("commits = %v, want none", env.pds.Commits())
	}
}

func TestRepointingToAnHTTPFeedFollowsItsHTTPSURL(t *testing.T) {
	env, user := subscribe(t)
	seedFeed(t, env.client, user, env.pds, "3la", exampleFeed)
	tests.ServeFeeds(env.client, "https://moved.example.com/feed.xml")

	tests.AssertRedirectedBackWithoutErrors(t, send(t, env.reader, http.MethodPatch, "/sources/3la", map[string]any{"feedUrl": "http://moved.example.com/feed.xml"}))

	if source, _ := env.pds.Records(lexicon.Subscription)["3la"]["source"].(map[string]any); source["feedUrl"] != "https://moved.example.com/feed.xml" {
		t.Errorf("record feedUrl = %v, want the https URL", source["feedUrl"])
	}
}
