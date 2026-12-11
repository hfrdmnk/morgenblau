package settings_test

import (
	"reflect"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/eventtest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/events"
	"app/lexicon"
	"app/models"
	"app/tests"
)

type importSource struct {
	FeedURL string   `json:"feedUrl"`
	Title   string   `json:"title,omitempty"`
	SiteURL string   `json:"siteUrl,omitempty"`
	Tags    []string `json:"tags,omitempty"`
}

type importPlan struct {
	Sources  []importSource `json:"sources"`
	Warnings []string       `json:"warnings"`
}

type importFailure struct {
	FeedURL string `json:"feedUrl"`
	Message string `json:"message"`
}

type importResult struct {
	Added     int             `json:"added"`
	Updated   int             `json:"updated"`
	Unchanged int             `json:"unchanged"`
	Failures  []importFailure `json:"failures"`
}

const (
	channelFeed  = "https://www.youtube.com/feeds/videos.xml?channel_id=UCaaaaaaaaaaaaaaaaaaaaaa"
	channelLong  = "https://www.youtube.com/feeds/videos.xml?playlist_id=UULFaaaaaaaaaaaaaaaaaaaaaa"
	exampleFeed  = "https://example.com/feed"
	otherFeed    = "https://other.example.com/feed"
	createdAtPDS = "2026-01-01T00:00:00Z"
)

type importEnv struct {
	client *laraveltest.Client
	reader *laraveltest.Client
	user   models.User
	pds    *tests.PDS
	events *eventtest.Fake
}

func importing(t *testing.T) importEnv {
	t.Helper()
	client := newClient(t)
	dispatched := eventtest.New(client, eventtest.Only(events.ReaderNeedsSync{}, events.FeedNeedsFetch{}))
	reader, user, pds := tests.SignIn(t, client)
	return importEnv{client: client, reader: reader, user: user, pds: pds, events: dispatched}
}

func (env importEnv) prepare(t *testing.T, body map[string]any) importPlan {
	t.Helper()
	res := submit(t, env.reader, "/sources/import/prepare", body).AssertOK().AssertInertia("Settings/Import").AssertValid()
	return res.Flash[importPlan]("importPlan")
}

func (env importEnv) importSources(t *testing.T, sources ...importSource) importResult {
	t.Helper()
	res := submit(t, env.reader, "/sources/import", map[string]any{"sources": sources}).AssertOK().AssertInertia("Settings/Import").AssertValid()
	return res.Flash[importResult]("imported")
}

func rssRecord(feedURL, siteURL string, fields map[string]any) map[string]any {
	record := map[string]any{"$type": lexicon.Subscription, "source": rssSource(feedURL, siteURL), "createdAt": createdAtPDS}
	for key, value := range fields {
		record[key] = value
	}
	return record
}

func TestTheImportPageListsSourcesOnlyWhenAsked(t *testing.T) {
	env := importing(t)
	follow(env.client, env.user, followed{feedURL: exampleFeed, title: new("Example Feed")})

	page := env.reader.Get("/settings/import").AssertOK().AssertInertia("Settings/Import").AssertProp("pendingFetches", 0)
	page.AssertPropMissing("feeds")

	reload := page.ReloadOnly("feeds", "pendingFetches").AssertOK()
	feeds := reload.Prop[[]map[string]any]("feeds")
	if len(feeds) != 1 || feeds[0]["feedUrl"] != exampleFeed || feeds[0]["fetchStatus"] != "waiting" {
		t.Errorf("feeds = %v, want the reader's source with its fetch status", feeds)
	}
}

func TestPreparingAnOPMLFileTurnsFoldersIntoTagsWithoutTouchingThePDS(t *testing.T) {
	env := importing(t)
	opml := `<?xml version="1.0"?><opml version="2.0"><head><title>Example</title></head><body>
	<outline text="Technology"><outline title="AI"><outline type="rss" text="Example &amp; News" xmlUrl="https://example.com/feed?a=1&amp;b=2" htmlUrl="https://example.com/"/></outline></outline>
	<outline text="Favorites"><outline title="Other title" xmlUrl="https://example.com/feed?a=1&amp;b=2"/></outline>
	<outline text="technology"><outline xmlUrl="https://example.com/feed?a=1&amp;b=2"/></outline>
	<outline title="Unfiled" xmlUrl="https://other.example.com/feed"/>
	<outline text="Invalid" xmlUrl="javascript:alert(1)"/>
	<outline text="` + strings.Repeat("x", 65) + `"><outline xmlUrl="https://third.example.com/feed"/></outline>
	</body></opml>`

	plan := env.prepare(t, map[string]any{"provider": "opml", "opml": opml})

	want := []importSource{
		{FeedURL: "https://example.com/feed?a=1&b=2", Title: "Example & News", SiteURL: "https://example.com/", Tags: []string{"Technology", "AI", "Favorites"}},
		{FeedURL: otherFeed, Title: "Unfiled"},
	}
	if !reflect.DeepEqual(plan.Sources, want) {
		t.Errorf("sources = %#v, want %#v", plan.Sources, want)
	}
	if !reflect.DeepEqual(plan.Warnings, []string{
		"Invalid: A valid HTTP or HTTPS feed URL is required",
		"https://third.example.com/feed: Tags must fit within 10 tags of 64 characters each",
	}) {
		t.Errorf("warnings = %#v", plan.Warnings)
	}
	if len(env.pds.Commits()) != 0 {
		t.Errorf("preparing committed %v", env.pds.Commits())
	}
}

func TestPreparingRejectsWhatIsNotAnOPMLDocument(t *testing.T) {
	env := importing(t)
	for input, message := range map[string]string{
		`<html/>`:                     "Choose a valid OPML file with a body element",
		`<opml/>`:                     "Choose a valid OPML file with a body element",
		`<opml><body/></opml><opml/>`: "Unexpected content after the OPML document",
		`<opml><body>` + strings.Repeat(`<outline text="Folder">`, 65) + `<outline xmlUrl="https://example.com/feed"/>` + strings.Repeat(`</outline>`, 65) + `</body></opml>`: "OPML folders are nested too deeply",
		`<!DOCTYPE opml [<!ENTITY x SYSTEM "file:///etc/passwd">]><opml><body><outline text="&x;"/></body></opml>`:                                                            "Choose a valid OPML file with a body element",
	} {
		submit(t, env.reader, "/sources/import/prepare", map[string]any{"provider": "opml", "opml": input}).
			AssertOK().AssertInvalidMessage("opml", message).AssertFlashMissing("importPlan")
	}
	submit(t, env.reader, "/sources/import/prepare", map[string]any{"provider": "feedly"}).
		AssertInvalidMessage("provider", "Choose OPML, YouTube, Skyreader, or Glean")
}

func TestPreparingAYouTubeTakeoutCSV(t *testing.T) {
	env := importing(t)
	input := "\ufeffKanal-ID,Kanal-URL,Kanaltitel\r\n" +
		"UCaaaaaaaaaaaaaaaaaaaaaa,http://www.youtube.com/channel/UCaaaaaaaaaaaaaaaaaaaaaa,\"Example, videos\"\r\n" +
		"UCbbbbbbbbbbbbbbbbbbbbbb,https://other.example.com/not-youtube,\"Example \"\"Two\"\"\"\r\n" +
		"UCaaaaaaaaaaaaaaaaaaaaaa,http://www.youtube.com/channel/UCaaaaaaaaaaaaaaaaaaaaaa,Duplicate\r\n" +
		"bad-id,https://www.youtube.com/channel/bad-id,Invalid channel\r\n"

	plan := env.prepare(t, map[string]any{"provider": "youtube", "csv": input})

	want := []importSource{
		{FeedURL: channelFeed, SiteURL: "https://www.youtube.com/channel/UCaaaaaaaaaaaaaaaaaaaaaa", Title: "Example, videos"},
		{FeedURL: "https://www.youtube.com/feeds/videos.xml?channel_id=UCbbbbbbbbbbbbbbbbbbbbbb", SiteURL: "https://www.youtube.com/channel/UCbbbbbbbbbbbbbbbbbbbbbb", Title: `Example "Two"`},
	}
	if !reflect.DeepEqual(plan.Sources, want) || !reflect.DeepEqual(plan.Warnings, []string{"Row 5: invalid YouTube channel ID"}) {
		t.Errorf("plan = %#v, want %#v and one warning; Takeout localizes the header names but keeps the column order", plan, want)
	}

	empty := env.prepare(t, map[string]any{"provider": "youtube", "csv": "Channel Id,Channel Url,Channel Title\n"})
	if len(empty.Sources) != 0 || len(empty.Warnings) != 0 || empty.Sources == nil {
		t.Errorf("empty export = %#v, want an empty plan", empty)
	}

	for input, message := range map[string]string{
		"":          "Choose the YouTube subscriptions CSV file from Google Takeout",
		"not a csv": "Choose the YouTube subscriptions CSV file from Google Takeout",
		"Channel Id,Channel Url,Channel Title\nUCaaaaaaaaaaaaaaaaaaaaaa,missing-title\n":  "Could not read the YouTube subscriptions CSV file",
		"Channel Id,Channel Url,Channel Title\nUCaaaaaaaaaaaaaaaaaaaaaa,url,\"unclosed\n": "Could not read the YouTube subscriptions CSV file",
	} {
		submit(t, env.reader, "/sources/import/prepare", map[string]any{"provider": "youtube", "csv": input}).AssertInvalidMessage("csv", message)
	}
}

func TestPreparingFromAnotherAppReadsItsRecordsFromThePDS(t *testing.T) {
	for _, provider := range []string{"skyreader", "glean"} {
		t.Run(provider, func(t *testing.T) {
			env := importing(t)
			collection := map[string]string{"skyreader": "app.skyreader.feed.subscription", "glean": "at.glean.subscription"}[provider]
			env.pds.Put(collection, "3a", map[string]any{"feedUrl": exampleFeed, "title": "Example", "category": "Reading", "tags": []any{"Tech"}, "customTitle": "My title"})
			env.pds.Put(collection, "3b", map[string]any{"feedUrl": exampleFeed, "category": "Favorites"})
			env.pds.Put(collection, "3c", map[string]any{"sourceType": "atproto.documents", "subjectDid": "did:plc:publisher"})
			env.pds.Put(collection, "3d", map[string]any{"feedUrl": "file:///private"})

			plan := env.prepare(t, map[string]any{"provider": provider})

			wantTags, wantTitle := []string{"Reading", "Favorites"}, "Example"
			if provider == "skyreader" {
				wantTags, wantTitle = []string{"Reading", "Tech", "Favorites"}, "My title"
			}
			if len(plan.Sources) != 1 || len(plan.Warnings) != 2 || plan.Sources[0].Title != wantTitle || !reflect.DeepEqual(plan.Sources[0].Tags, wantTags) {
				t.Errorf("plan = %#v", plan)
			}
			if len(env.pds.Commits()) != 0 {
				t.Errorf("preparing committed %v", env.pds.Commits())
			}

			env.pds.Close()
			submit(t, env.reader, "/sources/import/prepare", map[string]any{"provider": provider}).
				AssertInvalidMessage("upstream_error", "Could not read the subscriptions in your account. Try again.")
		})
	}
}

func TestImportMergesIntoExistingRecordsAndARetryChangesNothing(t *testing.T) {
	env := importing(t)
	env.pds.Put(lexicon.Subscription, "3old", rssRecord(exampleFeed, "https://example.com", map[string]any{"title": "My title", "primary": true, "tags": []any{"Existing"}, "extra": "preserve"}))
	sources := []importSource{
		{FeedURL: exampleFeed, Title: "Imported title", Tags: []string{"existing", "New"}},
		{FeedURL: otherFeed, Title: "Other", Tags: []string{"Fresh"}},
	}

	if got := env.importSources(t, sources...); !reflect.DeepEqual(got, importResult{Added: 1, Updated: 1, Failures: []importFailure{}}) {
		t.Fatalf("result = %#v", got)
	}

	merged := env.pds.Records(lexicon.Subscription)["3old"]
	if merged["title"] != "My title" || merged["primary"] != true || merged["extra"] != "preserve" || !reflect.DeepEqual(merged["tags"], []any{"Existing", "New"}) {
		t.Errorf("merged record = %v, want the reader's metadata kept and the tags merged", merged)
	}
	var created map[string]any
	for rkey, record := range env.pds.Records(lexicon.Subscription) {
		if rkey != "3old" {
			created = record
		}
	}
	if created["$type"] != lexicon.Subscription || created["title"] != "Other" || !reflect.DeepEqual(created["tags"], []any{"Fresh"}) {
		t.Errorf("created record = %v", created)
	}

	sub := subscriptionAt(t, env, exampleFeed)
	if sub.Rkey != "3old" || !sub.IsPrimary || deref(sub.Title) != "My title" || !reflect.DeepEqual(sub.Tags.V, []string{"Existing", "New"}) {
		t.Errorf("mirrored subscription = %+v", sub)
	}
	if other := subscriptionAt(t, env, otherFeed); deref(other.Title) != "Other" || !reflect.DeepEqual(other.Tags.V, []string{"Fresh"}) {
		t.Errorf("mirrored new subscription = %+v", other)
	}
	env.events.AssertDispatchedTimes[events.FeedNeedsFetch](2)

	commits := len(env.pds.Commits())
	if got := env.importSources(t, sources...); !reflect.DeepEqual(got, importResult{Unchanged: 2, Failures: []importFailure{}}) {
		t.Errorf("retry = %#v, want both unchanged", got)
	}
	if len(env.pds.Commits()) != commits {
		t.Errorf("a retry committed again: %v", env.pds.Commits()[commits:])
	}
}

func TestImportReportsEachSourceThatFailsToCommit(t *testing.T) {
	env := importing(t)
	env.pds.FailCommits(true)

	got := env.importSources(t, importSource{FeedURL: exampleFeed}, importSource{FeedURL: otherFeed})

	if got.Added != 0 || len(got.Failures) != 2 || got.Failures[0].FeedURL != exampleFeed || got.Failures[0].Message != "Could not confirm that this source was saved. Retry safely to check or finish it." {
		t.Errorf("result = %#v, want each source reported as failed", got)
	}
	env.client.AssertDatabaseCount("subscriptions", 0)
	env.events.AssertNothingDispatched()
}

func TestImportRefusesBatchesItCannotTakeWhole(t *testing.T) {
	env := importing(t)
	six := make([]importSource, 6)
	for i := range six {
		six[i] = importSource{FeedURL: "https://example.com/feed" + string(rune('a'+i))}
	}
	for _, batch := range [][]importSource{nil, six} {
		submit(t, env.reader, "/sources/import", map[string]any{"sources": batch}).AssertInvalidMessage("sources", "Import between 1 and 5 sources per batch")
	}
	submit(t, env.reader, "/sources/import", map[string]any{"sources": []importSource{{FeedURL: "javascript:alert(1)", Title: "Bad"}}}).
		AssertInvalidMessage("sources", "Bad: A valid HTTP or HTTPS feed URL is required")
	if len(env.pds.Commits()) != 0 {
		t.Errorf("a refused batch committed %v", env.pds.Commits())
	}
}

func TestImportLeavesARecordWithInvalidMetadataAlone(t *testing.T) {
	env := importing(t)
	env.pds.Put(lexicon.Subscription, "3bad", map[string]any{"$type": lexicon.Subscription, "source": rssSource(exampleFeed, ""), "tags": []any{42}, "createdAt": createdAtPDS})

	got := env.importSources(t, importSource{FeedURL: exampleFeed})

	want := []importFailure{{FeedURL: exampleFeed, Message: "Your existing subscription to this source has details Morgenblau can’t read, so it left the source as it is."}}
	if !reflect.DeepEqual(got.Failures, want) || len(env.pds.Commits()) != 0 {
		t.Errorf("result = %#v, commits = %v", got, env.pds.Commits())
	}
}

func TestImportMergesIntoAChannelFollowedAtItsLongFormURL(t *testing.T) {
	env := importing(t)
	env.pds.Put(lexicon.Subscription, "3long", rssRecord(channelLong, "", map[string]any{"title": "Example Channel", "tags": []any{"Video"}}))

	got := env.importSources(t, importSource{FeedURL: channelFeed, Title: "Example Channel", Tags: []string{"Tech"}})

	if !reflect.DeepEqual(got, importResult{Updated: 1, Failures: []importFailure{}}) || len(env.pds.Records(lexicon.Subscription)) != 1 {
		t.Fatalf("result = %#v, records = %v; want the tag merged into the followed long-form record", got, env.pds.Records(lexicon.Subscription))
	}
	if sub := subscriptionAt(t, env, channelLong); sub.Rkey != "3long" || !reflect.DeepEqual(sub.Tags.V, []string{"Video", "Tech"}) {
		t.Errorf("mirrored subscription = %+v", sub)
	}
	env.client.AssertDatabaseMissing("feeds", db.Values{"feed_url": channelFeed})
}

func TestImportMirrorsARecordWhoseCreateResponseWasLost(t *testing.T) {
	env := importing(t)
	env.pds.Put(lexicon.Subscription, "3lost", rssRecord(exampleFeed, "", nil))

	got := env.importSources(t, importSource{FeedURL: exampleFeed})

	if !reflect.DeepEqual(got, importResult{Unchanged: 1, Failures: []importFailure{}}) || len(env.pds.Commits()) != 0 {
		t.Fatalf("result = %#v, commits = %v", got, env.pds.Commits())
	}
	if sub := subscriptionAt(t, env, exampleFeed); sub.Rkey != "3lost" {
		t.Errorf("mirrored subscription = %+v", sub)
	}
	env.events.AssertDispatched(func(e events.FeedNeedsFetch) bool { return e.UserID == env.user.ID && e.RunID != "" })
	env.reader.Get("/settings/import").AssertProp("pendingFetches", 1)
}

func subscriptionAt(t *testing.T, env importEnv, feedURL string) models.Subscription {
	t.Helper()
	feed, err := model.Query[models.Feed]().WhereEq("feed_url", feedURL).First(env.client.Context())
	if err != nil {
		t.Fatalf("feed %s: %v", feedURL, err)
	}
	sub, err := model.Query[models.Subscription]().WhereEq("user_id", env.user.ID).WhereEq("feed_id", feed.ID).First(env.client.Context())
	if err != nil {
		t.Fatalf("subscription to %s: %v", feedURL, err)
	}
	return sub
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func TestPreparingAnImportPrefersHTTPSAndMergesTheTwoSchemes(t *testing.T) {
	env := importing(t)
	tests.ServeFeeds(env.client, "https://secure.example.com/feed")
	opml := `<opml version="2.0"><body>
	<outline text="Secure" xmlUrl="http://secure.example.com/feed"/>
	<outline text="Secure again"><outline xmlUrl="https://secure.example.com/feed"/></outline>
	<outline text="Plain" xmlUrl="http://plain.example.com/feed"/>
	</body></opml>`

	plan := env.prepare(t, map[string]any{"provider": "opml", "opml": opml})

	want := []importSource{
		{FeedURL: "https://secure.example.com/feed", Title: "Secure", Tags: []string{"Secure again"}},
		{FeedURL: "http://plain.example.com/feed", Title: "Plain"},
	}
	if !reflect.DeepEqual(plan.Sources, want) {
		t.Errorf("sources = %#v, want %#v", plan.Sources, want)
	}
}
