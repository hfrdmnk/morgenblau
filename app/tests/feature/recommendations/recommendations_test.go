package recommendations_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/lexicon"
	"app/models"
	"app/tests"
)

const (
	curatorDID  = "did:plc:curator"
	page        = "/user/" + curatorDID + "/recommendations"
	publication = "at://did:plc:publisher/site.standard.publication/3pub"
	listURI     = "at://" + curatorDID + "/" + lexicon.Collection + "/" + lexicon.OwnCollection
)

type curated struct {
	client  *laraveltest.Client
	pds     *tests.PDS
	curator models.User
	list    models.Collection
}

func curate(t *testing.T) curated {
	t.Helper()
	client := tests.New(t, laraveltest.Env(map[string]string{"APP_URL": "https://app.example.com"}))
	pds := tests.NewPDS(t)
	pds.Install(client)
	pds.AddAccount(curatorDID, "curator.example")
	curator := client.Create(factories.User, func(u *models.User) { u.DID, u.Handle = curatorDID, new("curator.example") })
	followFeed(client, curator, "https://blog.example.com/feed.xml", "rss", "Zulu Catalog Title")
	followFeed(client, curator, "https://www.youtube.com/feeds/videos.xml?channel_id=UCaaaaaaaaaaaaaaaaaaaaaa", "rss", "Example Channel")
	followFeed(client, curator, publication, "standardfeed", "Example Publication")
	followFeed(client, curator, "https://kept.example.com/feed.xml", "rss", "Not Recommended")
	list := client.Create(factories.Collection.For(curator, "user"), func(c *models.Collection) {
		c.AtURI = listURI
		c.Items = db.NewJSON([]models.CollectionItem{
			{Kind: "rss", Key: "http://blog.example.com/feed.xml", Title: "An Example Blog"},
			{Kind: "rss", Key: "https://www.youtube.com/feeds/videos.xml?channel_id=UCaaaaaaaaaaaaaaaaaaaaaa"},
			{Kind: "standardfeed", Key: publication},
			{Kind: "rss", Key: "https://unfollowed.example.com/feed.xml", Title: "Unfollowed Since"},
		})
	})
	return curated{client: client, pds: pds, curator: curator, list: list}
}

func followFeed(client *laraveltest.Client, user models.User, feedURL, kind, title string) models.Subscription {
	feed := client.Create(factories.Feed, func(f *models.Feed) { f.FeedURL, f.Kind, f.Title = feedURL, kind, &title })
	return client.Create(factories.Subscription.For(user, "user").For(feed, "feed"), func(s *models.Subscription) { s.Kind = kind })
}

func keys(sources []map[string]any) []string {
	out := make([]string, 0, len(sources))
	for _, s := range sources {
		out = append(out, s["key"].(string)+" following="+map[bool]string{true: "yes", false: "no"}[s["following"].(bool)])
	}
	return out
}

func TestAVisitorSeesOnlyTheSourcesTheCuratorStillFollows(t *testing.T) {
	c := curate(t)
	c.pds.Put("app.bsky.actor.profile", "self", map[string]any{"$type": "app.bsky.actor.profile", "displayName": "Example Person"})

	res := c.client.Get(page).AssertOK().AssertInertia("Recommendations/Show").AssertProp("did", curatorDID)
	res.AssertHeader("Link", `<`+page+`.opml>; rel="blogroll"; type="text/x-opml"`)
	list := res.Prop[map[string]any]("recommendations")
	sources := res.Prop[[]map[string]any]("recommendations.sources")

	want := []string{
		"https://blog.example.com/feed.xml following=no",
		"https://www.youtube.com/feeds/videos.xml?channel_id=UCaaaaaaaaaaaaaaaaaaaaaa following=no",
		publication + " following=no",
	}
	if got := keys(sources); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("sources =\n%s\nwant the followed items, A to Z by the title the list gives them, and nothing the curator unfollowed:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if sources[0]["title"] != "An Example Blog" || sources[1]["kind"] != "youtube" || sources[2]["kind"] != "standardfeed" || sources[2]["feedUrl"] != nil {
		t.Errorf("sources = %v", sources)
	}
	if list["handle"] != "curator.example" || list["displayName"] != "Example Person" {
		t.Errorf("recommendations = %v, want the curator's handle and the display name from their profile for the title", list)
	}
}

func TestEveryAbsentListLooksTheSameAsAnUnknownReader(t *testing.T) {
	c := curate(t)
	hidden := c.client.Create(factories.User, func(u *models.User) { u.DID = "did:plc:hidden" })
	followFeed(c.client, hidden, "https://hidden.example.com/feed.xml", "rss", "Hidden")
	c.client.Create(factories.Collection.For(hidden, "user"), func(c *models.Collection) {
		c.HiddenAt = new(time.Now())
		c.Items = db.NewJSON([]models.CollectionItem{{Kind: "rss", Key: "https://hidden.example.com/feed.xml"}})
	})
	stale := c.client.Create(factories.User, func(u *models.User) { u.DID = "did:plc:stale" })
	c.client.Create(factories.Collection.For(stale, "user"), func(c *models.Collection) {
		c.Items = db.NewJSON([]models.CollectionItem{{Kind: "rss", Key: "https://gone.example.com/feed.xml"}})
	})
	elsewhere := c.client.Create(factories.User, func(u *models.User) { u.DID = "did:plc:elsewhere" })
	followFeed(c.client, elsewhere, "https://other.example.com/feed.xml", "rss", "Other")
	c.client.Create(factories.Collection.For(elsewhere, "user"), func(c *models.Collection) {
		c.Rkey = "starter"
		c.Items = db.NewJSON([]models.CollectionItem{{Kind: "rss", Key: "https://other.example.com/feed.xml"}})
	})
	c.client.Create(factories.User, func(u *models.User) { u.DID = "did:plc:nolist" })

	absent := func(did string) (int, string) {
		res := c.client.Get("/user/" + did + "/recommendations")
		return res.Status, strings.ReplaceAll(res.Body, did, "DID")
	}
	wantStatus, wantBody := absent("did:plc:neverhere")
	if wantStatus != http.StatusNotFound {
		t.Fatalf("unknown reader status = %d, want 404", wantStatus)
	}
	for name, did := range map[string]string{
		"reader without a list":              "did:plc:nolist",
		"list Morgenblau hid":                "did:plc:hidden",
		"list of sources no longer followed": "did:plc:stale",
		"list under another key":             "did:plc:elsewhere",
		"handle nobody publishes under":      "nobody.example",
	} {
		status, body := absent(did)
		if status != wantStatus || body != wantBody {
			t.Errorf("%s: %d %q, want the same answer as an unknown reader: %d %q", name, status, body, wantStatus, wantBody)
		}
		c.client.Get("/user/" + did + "/recommendations.opml").AssertNotFound()
		c.client.Get("/user/" + did + "/avatar/bafyreiexample").AssertNotFound()
	}
}

func TestAHandleRedirectsToTheListsLastingAddress(t *testing.T) {
	c := curate(t)

	c.client.WithoutRedirects().Get("/user/Curator.Example/recommendations").AssertRedirect(page)
}

func TestTheListDownloadsAsOPMLForOtherReaders(t *testing.T) {
	c := curate(t)

	res := c.client.WithHeader("Origin", "https://reader.example.com").Get(page + ".opml").AssertOK()
	res.AssertHeader("Content-Type", "text/x-opml; charset=utf-8").AssertHeader("Access-Control-Allow-Origin", "*")
	for _, want := range []string{
		"<title>@curator.example’s recommendations on Morgenblau</title>",
		`<outline text="An Example Blog" title="An Example Blog" type="rss" xmlUrl="https://blog.example.com/feed.xml"`,
		`xmlUrl="https://www.youtube.com/feeds/videos.xml?channel_id=UCaaaaaaaaaaaaaaaaaaaaaa"`,
	} {
		if !strings.Contains(res.Body, want) {
			t.Errorf("OPML lacks %s:\n%s", want, res.Body)
		}
	}
	if strings.Contains(res.Body, "unfollowed.example.com") || strings.Contains(res.Body, "kept.example.com") {
		t.Errorf("OPML lists sources outside the served list:\n%s", res.Body)
	}
}

func TestASignedInReaderSeesWhatTheyFollowAndHowManyReadersAdded(t *testing.T) {
	c := curate(t)
	user := c.client.Create(factories.User)
	followFeed(c.client, user, "http://www.youtube.com/feeds/videos.xml?channel_id=UCaaaaaaaaaaaaaaaaaaaaaa", "rss", "Example Channel")
	reader := c.pds.SignIn(t, c.client, user)
	for range 9 {
		followed := followFeed(c.client, c.client.Create(factories.User), "https://reader-"+syntax.NewTIDNow(0).String()+".example.com/feed.xml", "rss", "Elsewhere")
		db.Table("subscriptions").WhereEq("id", followed.ID).Update(c.client.Context(), db.Values{"via_uri": listURI})
	}

	res := reader.Get(page).AssertOK()
	if got := keys(res.Prop[[]map[string]any]("recommendations.sources")); got[1] != "https://www.youtube.com/feeds/videos.xml?channel_id=UCaaaaaaaaaaaaaaaaaaaaaa following=yes" || strings.Count(strings.Join(got, ","), "following=yes") != 1 {
		t.Errorf("sources = %v, want only the channel the reader follows marked, whatever its scheme", got)
	}
	res.AssertPropMissing("recommendations.readers")

	followed := followFeed(c.client, c.client.Create(factories.User), "https://tenth.example.com/feed.xml", "rss", "Tenth")
	db.Table("subscriptions").WhereEq("id", followed.ID).Update(c.client.Context(), db.Values{"via_uri": listURI})
	reader.Get(page).AssertOK().AssertProp("recommendations.readers", float64(10))
}

func TestFollowingFromTheListRecordsWhichListItCameFrom(t *testing.T) {
	c := curate(t)
	reader, user, pds := tests.SignIn(t, c.client)
	pds.AddAccount(curatorDID, "curator.example")
	version := tests.AssetVersion(reader, page)

	follow := func(sources ...string) {
		tests.InertiaJSON(t, reader.WithoutRedirects().From("http://localhost"+page).WithHeader("X-Inertia-Version", version), http.MethodPost, page+"/follows", map[string]any{"sources": sources}).AssertRedirect(page)
	}
	follow("https://blog.example.com/feed.xml", publication)

	var rss, sidecar map[string]any
	for _, record := range pds.Records(lexicon.Subscription) {
		source := record["source"].(map[string]any)
		if source["feedUrl"] == "https://blog.example.com/feed.xml" {
			rss = record
		}
		if source["publication"] == publication {
			sidecar = record
		}
	}
	for name, record := range map[string]map[string]any{"feed": rss, "publication sidecar": sidecar} {
		via, _ := record["via"].(map[string]any)
		if via["uri"] != listURI || via["cid"] != c.list.CID {
			t.Errorf("%s record = %v, want via pointing at the list version the reader saw", name, record)
		}
	}
	if rss["title"] != "An Example Blog" || sidecar["title"] != "Example Publication" {
		t.Errorf("titles = %q and %q, want the titles the list shows", rss["title"], sidecar["title"])
	}
	c.client.AssertDatabaseHas("subscriptions", db.Values{"user_id": user.ID, "via_uri": listURI, "via_cid": c.list.CID, "kind": "rss", "title": "An Example Blog"})
	c.client.AssertDatabaseHas("subscriptions", db.Values{"user_id": user.ID, "via_uri": listURI, "kind": "standardfeed"})
}

func TestAListTitledByItsCuratorKeepsThatTitleOnThePageAndInOPML(t *testing.T) {
	c := curate(t)
	name, description := "Slow Web Picks", "Blogs that post rarely and well."
	if _, err := db.Table("collections").WhereEq("id", c.list.ID).Update(c.client.Context(), db.Values{"name": name, "description": description}); err != nil {
		t.Fatal(err)
	}

	c.client.Get(page).AssertOK().AssertProp("recommendations.name", name).AssertProp("recommendations.description", description)
	if body := c.client.Get(page + ".opml").AssertOK().Body; !strings.Contains(body, "<title>Slow Web Picks on Morgenblau</title>") {
		t.Errorf("OPML title missing the list's own title:\n%s", body)
	}
}

func TestACuratorWhoseSignInPredatesListsIsAskedToSignInAgain(t *testing.T) {
	c := curate(t)
	curator := c.pds.SignIn(t, c.client, c.curator)
	editor := "/sources?view=recommendations"
	version := tests.AssetVersion(curator, editor)
	c.pds.RefuseCommitsAfter(0, http.StatusForbidden)

	res := tests.InertiaJSON(t, curator.WithoutRedirects().From("http://localhost"+editor).WithHeader("X-Inertia-Version", version), http.MethodPut, "/sources/recommendations", map[string]any{"name": "Slow Web Picks", "description": "", "sources": []string{publication}})

	tests.AssertRedirectedBackWithError(t, res, "reauth_required", "Sign in again to publish your Recommendations.")
	c.client.AssertDatabaseHas("collections", db.Values{"user_id": c.curator.ID, "cid": c.list.CID})
}

func TestTheCuratorPublishesTheirListAndTakesItOfflineByEmptyingIt(t *testing.T) {
	c := curate(t)
	curator := c.pds.SignIn(t, c.client, c.curator)
	editor := "/sources?view=recommendations"
	version := tests.AssetVersion(curator, editor)
	save := func(body map[string]any) {
		tests.InertiaJSON(t, curator.WithoutRedirects().From("http://localhost"+editor).WithHeader("X-Inertia-Version", version), http.MethodPut, "/sources/recommendations", body).AssertRedirect(editor)
	}

	draft := curator.Get(editor).AssertOK().AssertInertia("Sources/Index").AssertProp("recommendations.published", true)
	if got := draft.Prop[[]string]("recommendations.selected"); strings.Join(got, ",") != "https://blog.example.com/feed.xml,https://www.youtube.com/feeds/videos.xml?channel_id=UCaaaaaaaaaaaaaaaaaaaaaa,"+publication {
		t.Errorf("selected = %v, want the listed sources the curator still follows, keyed by the feed they follow", got)
	}

	save(map[string]any{"name": " Slow Web Picks ", "description": "Blogs that post rarely.", "sources": []string{"https://kept.example.com/feed.xml", publication}})
	record := c.pds.Records(lexicon.Collection)[lexicon.OwnCollection]
	if record["name"] != "Slow Web Picks" || len(record["items"].([]any)) != 2 {
		t.Fatalf("record = %v, want the trimmed title and the two chosen sources", record)
	}
	got := keys(c.client.Get(page).AssertOK().AssertProp("recommendations.name", "Slow Web Picks").Prop[[]map[string]any]("recommendations.sources"))
	if strings.Join(got, ",") != publication+" following=no,https://kept.example.com/feed.xml following=no" {
		t.Errorf("public sources = %v, want exactly the two just chosen", got)
	}

	save(map[string]any{"name": "Slow Web Picks", "description": "Blogs that post rarely.", "sources": []string{}})
	c.client.Get(page).AssertNotFound()
	curator.Get(editor).AssertOK().
		AssertProp("recommendations.published", false).
		AssertProp("recommendations.name", "Slow Web Picks").
		AssertProp("recommendations.description", "Blogs that post rarely.")
}
