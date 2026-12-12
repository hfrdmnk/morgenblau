package settings_test

import (
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/webtest"

	"app/lexicon"
	"app/models"
	"app/tests"
)

const (
	skyreaderSpace  = "app.skyreader.space.subscriptions"
	skyreaderList   = "app.skyreader.feed.subscription"
	skyreaderScope  = "space:app.skyreader.space.subscriptions?skey=self&collection=app.skyreader.feed.subscription&action=read"
	privateFeed     = "https://private.example.com/feed"
	privateTwinFeed = "https://example.com/feed"
)

type listPlan struct {
	Sources     []importSource `json:"sources"`
	Warnings    []string       `json:"warnings"`
	Provider    string         `json:"provider"`
	PrivateList string         `json:"privateList"`
}

func (env importEnv) prepareList(t *testing.T, provider string) listPlan {
	t.Helper()
	res := submit(t, env.reader, "/sources/import/prepare", map[string]any{"provider": provider}).AssertOK().AssertInertia("Settings/Import").AssertValid()
	return res.Flash[listPlan]("importPlan")
}

func (env importEnv) allow(t *testing.T, provider string) *webtest.Response {
	t.Helper()
	submit(t, env.reader.WithoutRedirects(), "/sources/import/private", map[string]any{"provider": provider}).
		AssertConflict().AssertHeader("X-Inertia-Location", "https://host.example.com/oauth/authorize?request_uri=urn%3Aexample")
	query := url.Values{"state": {tests.GrantState}, "iss": {env.pds.URL}, "code": {"c1"}}
	env.reader.WithoutRedirects().Get("/oauth/callback?" + query.Encode()).
		AssertStatus(http.StatusSeeOther).AssertRedirect("/sources/import/private?" + query.Encode())
	return env.reader.Get("/sources/import/private?" + query.Encode()).AssertOK().AssertInertia("Settings/Import")
}

func skyreaderRecord(feedURL, title string) map[string]any {
	return map[string]any{"$type": skyreaderList, "feedUrl": feedURL, "title": title, "category": "Private", "createdAt": createdAtPDS}
}

func TestAPrivateSkyreaderListIsImportedAfterTheReaderAllowsIt(t *testing.T) {
	env := importing(t)
	env.pds.SupportSpaces()
	env.pds.PutForeign(skyreaderSpace, skyreaderList, "3p", skyreaderRecord(privateFeed, "Private Example"))
	grants := (&tests.Grants{PDS: env.pds}).Install(env.client)

	if plan := env.prepareList(t, "skyreader"); plan.PrivateList != "ask" || len(plan.Sources) != 0 {
		t.Fatalf("plan = %#v, want Morgenblau to ask before reading anything", plan)
	}
	if len(grants.Scopes) != 0 {
		t.Fatalf("asked the host for %v before the reader agreed", grants.Scopes)
	}

	plan := env.allow(t, "skyreader").Flash[listPlan]("importPlan")

	if !slices.Equal(grants.Scopes, []string{skyreaderScope}) {
		t.Errorf("requested %v, want only the read scope for the Skyreader list", grants.Scopes)
	}
	want := []importSource{{FeedURL: privateFeed, Title: "Private Example", Tags: []string{"Private"}}}
	if plan.Provider != "skyreader" || plan.PrivateList != "read" || !reflect.DeepEqual(plan.Sources, want) {
		t.Errorf("plan = %#v, want the private list ready to confirm", plan)
	}
	if grants.Revoked != 1 {
		t.Errorf("revoked %d grants, want the import grant revoked once it was read", grants.Revoked)
	}
	env.client.AssertDatabaseCount("oauth_sessions", 1)
	if len(env.pds.Commits()) != 0 {
		t.Errorf("reading the list committed %v", env.pds.Commits())
	}
}

func TestAReaderWhoDeclinesGetsTheirPublicList(t *testing.T) {
	env := importing(t)
	env.pds.SupportSpaces()
	env.pds.Put(skyreaderList, "3a", skyreaderRecord(exampleFeed, "Public Example"))
	env.pds.PutForeign(skyreaderSpace, skyreaderList, "3p", skyreaderRecord(privateFeed, "Private Example"))
	(&tests.Grants{PDS: env.pds, Refusal: "access_denied"}).Install(env.client)

	plan := env.allow(t, "skyreader").Flash[listPlan]("importPlan")

	want := []importSource{{FeedURL: exampleFeed, Title: "Public Example", Tags: []string{"Private"}}}
	if plan.PrivateList != "declined" || !reflect.DeepEqual(plan.Sources, want) {
		t.Errorf("plan = %#v, want only the public list, marked declined", plan)
	}
}

func TestAHostThatRefusesToAskForTheListImportsThePublicList(t *testing.T) {
	env := importing(t)
	env.pds.SupportSpaces()
	env.pds.Put(skyreaderList, "3a", skyreaderRecord(exampleFeed, "Public Example"))
	(&tests.Grants{PDS: env.pds, Unreachable: true}).Install(env.client)

	res := submit(t, env.reader.WithoutRedirects(), "/sources/import/private", map[string]any{"provider": "skyreader"})

	res.AssertStatus(http.StatusSeeOther).AssertRedirect("/settings/import")
	plan := env.reader.Get("/settings/import").AssertOK().Flash[listPlan]("importPlan")
	want := []importSource{{FeedURL: exampleFeed, Title: "Public Example", Tags: []string{"Private"}}}
	if plan.PrivateList != "unreadable" || !reflect.DeepEqual(plan.Sources, want) {
		t.Errorf("plan = %#v, want the public list, marked unreadable", plan)
	}
}

func TestAHostWithoutSpacesImportsThePublicListWithoutAsking(t *testing.T) {
	for host, prepare := range map[string]func(*tests.PDS){
		"method not implemented":          func(*tests.PDS) {},
		"older host without the methods":  (*tests.PDS).LackSpacesLikeAnOlderHost,
		"older host proxying the methods": (*tests.PDS).ProxySpaceMethodsLikeAnOlderHost,
	} {
		t.Run(host, func(t *testing.T) {
			env := importing(t)
			prepare(env.pds)
			env.pds.Put("at.glean.subscription", "3a", map[string]any{"feedUrl": exampleFeed, "title": "Public Example"})
			grants := (&tests.Grants{PDS: env.pds}).Install(env.client)

			plan := env.prepareList(t, "glean")

			if plan.PrivateList != "unsupported" || len(plan.Sources) != 1 || plan.Sources[0].FeedURL != exampleFeed {
				t.Errorf("plan = %#v, want the public list, marked unsupported", plan)
			}
			if len(grants.Scopes) != 0 {
				t.Errorf("asked the host for %v although it has no private lists", grants.Scopes)
			}
		})
	}
}

func TestAReaderWithAPublicAndAPrivateListGetsBothOnce(t *testing.T) {
	env := importing(t)
	env.pds.SupportSpaces()
	env.pds.Put(skyreaderList, "3a", map[string]any{"feedUrl": exampleFeed, "title": "Example", "category": "Public"})
	env.pds.Put(skyreaderList, "3b", map[string]any{"feedUrl": otherFeed, "title": "Other"})
	env.pds.PutForeign(skyreaderSpace, skyreaderList, "3a", map[string]any{"feedUrl": privateTwinFeed, "title": "Example", "category": "Private"})
	env.pds.PutForeign(skyreaderSpace, skyreaderList, "3p", skyreaderRecord(privateFeed, "Private Example"))
	(&tests.Grants{PDS: env.pds}).Install(env.client)

	plan := env.allow(t, "skyreader").Flash[listPlan]("importPlan")

	want := []importSource{
		{FeedURL: exampleFeed, Title: "Example", Tags: []string{"Public", "Private"}},
		{FeedURL: otherFeed, Title: "Other"},
		{FeedURL: privateFeed, Title: "Private Example", Tags: []string{"Private"}},
	}
	if !reflect.DeepEqual(plan.Sources, want) {
		t.Errorf("sources = %#v, want %#v", plan.Sources, want)
	}
}

func TestImportedSourcesLandWhereTheReadersStorageSays(t *testing.T) {
	for storage, keptPrivate := range map[string]bool{models.StoragePrivate: true, models.StoragePublic: false} {
		t.Run(storage, func(t *testing.T) {
			env := importing(t)
			env.pds.SupportSpaces()
			if keptPrivate {
				env.pds.KeepPrivate()
			}
			if _, err := db.Table("users").WhereEq("id", env.user.ID).Update(env.client.Context(), db.Values{"storage": storage}); err != nil {
				t.Fatal(err)
			}
			env.reader = reloaded(t, env.client, env.reader, env.user)
			env.pds.PutForeign(skyreaderSpace, skyreaderList, "3p", skyreaderRecord(privateFeed, "Private Example"))
			(&tests.Grants{PDS: env.pds}).Install(env.client)
			plan := env.allow(t, "skyreader").Flash[listPlan]("importPlan")

			if got := env.importSources(t, plan.Sources...); got.Added != 1 {
				t.Fatalf("result = %#v", got)
			}

			inSpace, public := env.pds.SpaceRecords(lexicon.Subscription), env.pds.Records(lexicon.Subscription)
			if keptPrivate && (len(inSpace) != 1 || len(public) != 0) || !keptPrivate && (len(inSpace) != 0 || len(public) != 1) {
				t.Errorf("space = %v, public = %v; want the import stored privately = %v", inSpace, public, keptPrivate)
			}
		})
	}
}
