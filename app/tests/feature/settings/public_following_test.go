package settings_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/tests"
)

const followingJSON = `{"did":"did:plc:reader","sources":[{"title":"another Example","kind":"rss","feedUrl":"https://another.example.com/feed","tags":["Reading"],"primary":false},{"title":"Example \u0026 \"Blog\" \u003c1\u003e","kind":"rss","feedUrl":"https://blog.example.com/feed.xml?a=1\u0026b=2","siteUrl":"https://blog.example.com/","tags":["Personal"],"primary":false},{"title":"Example Channel","kind":"youtube","feedUrl":"https://www.youtube.com/feeds/videos.xml?channel_id=UCaaaaaaaaaaaaaaaaaaaaaa","siteUrl":"https://www.youtube.com/channel/UCaaaaaaaaaaaaaaaaaaaaaa","tags":["Personal","Video"],"primary":false},{"title":"Example Publication","kind":"standardfeed","publication":"at://did:plc:publisher/site.standard.publication/3pub","siteUrl":"https://publication.example.com/","tags":["Publications"],"primary":true},{"title":"https://untagged.example.com/rss","kind":"rss","feedUrl":"https://untagged.example.com/rss","tags":[],"primary":true},{"title":"Unlinked Publication","kind":"standardfeed","publication":"at://did:plc:publisher/site.standard.publication/3new","tags":[],"primary":false}]}
`

const followingFilteredJSON = `{"did":"did:plc:reader","sources":[{"title":"Example \u0026 \"Blog\" \u003c1\u003e","kind":"rss","feedUrl":"https://blog.example.com/feed.xml?a=1\u0026b=2","siteUrl":"https://blog.example.com/","tags":["Personal"],"primary":false}]}
`

const followingOPML = `<?xml version="1.0" encoding="UTF-8"?>
<opml version="2.0">
  <head>
    <title>Following on Morgenblau</title>
  </head>
  <body>
    <outline text="https://untagged.example.com/rss" title="https://untagged.example.com/rss" type="rss" xmlUrl="https://untagged.example.com/rss"></outline>
    <outline text="Personal">
      <outline text="Example &amp; &#34;Blog&#34; &lt;1&gt;" title="Example &amp; &#34;Blog&#34; &lt;1&gt;" type="rss" xmlUrl="https://blog.example.com/feed.xml?a=1&amp;b=2" htmlUrl="https://blog.example.com/"></outline>
      <outline text="Example Channel" title="Example Channel" type="rss" xmlUrl="https://www.youtube.com/feeds/videos.xml?channel_id=UCaaaaaaaaaaaaaaaaaaaaaa" htmlUrl="https://www.youtube.com/channel/UCaaaaaaaaaaaaaaaaaaaaaa"></outline>
    </outline>
    <outline text="Publications">
      <outline text="Example Publication" title="Example Publication" type="link" htmlUrl="https://publication.example.com/" url="https://publication.example.com/"></outline>
    </outline>
    <outline text="Reading">
      <outline text="another Example" title="another Example" type="rss" xmlUrl="https://another.example.com/feed"></outline>
    </outline>
    <outline text="Video">
      <outline text="Example Channel" title="Example Channel" type="rss" xmlUrl="https://www.youtube.com/feeds/videos.xml?channel_id=UCaaaaaaaaaaaaaaaaaaaaaa" htmlUrl="https://www.youtube.com/channel/UCaaaaaaaaaaaaaaaaaaaaaa"></outline>
    </outline>
  </body>
</opml>
`

const followingFlatOPML = `<?xml version="1.0" encoding="UTF-8"?>
<opml version="2.0">
  <head>
    <title>Following on Morgenblau</title>
  </head>
  <body>
    <outline text="another Example" title="another Example" type="rss" xmlUrl="https://another.example.com/feed"></outline>
    <outline text="Example &amp; &#34;Blog&#34; &lt;1&gt;" title="Example &amp; &#34;Blog&#34; &lt;1&gt;" type="rss" xmlUrl="https://blog.example.com/feed.xml?a=1&amp;b=2" htmlUrl="https://blog.example.com/"></outline>
    <outline text="Example Publication" title="Example Publication" type="link" htmlUrl="https://publication.example.com/" url="https://publication.example.com/"></outline>
    <outline text="https://untagged.example.com/rss" title="https://untagged.example.com/rss" type="rss" xmlUrl="https://untagged.example.com/rss"></outline>
  </body>
</opml>
`

const emptyFollowingOPML = `<?xml version="1.0" encoding="UTF-8"?>
<opml version="2.0">
  <head>
    <title>Following on Morgenblau</title>
  </head>
  <body></body>
</opml>
`

const notFoundJSON = `{"code":"not_found","message":"not found"}
`

func publishedReader(t *testing.T, public bool) *laraveltest.Client {
	t.Helper()
	client := newClient(t)
	reader := client.Create(factories.User, func(u *models.User) { u.DID, u.PublicFollowing = readerDID, public })
	follow(client, reader, followed{feedURL: "https://www.youtube.com/feeds/videos.xml?channel_id=UCaaaaaaaaaaaaaaaaaaaaaa", title: new("Example Channel"), siteURL: new("https://www.youtube.com/channel/UCaaaaaaaaaaaaaaaaaaaaaa"), tags: []string{"Personal", "Video"}})
	follow(client, reader, followed{feedURL: "https://untagged.example.com/rss", primary: true})
	follow(client, reader, followed{feedURL: "https://blog.example.com/feed.xml?a=1&b=2", title: new(`Example & "Blog" <1>`), catalog: new("Zulu Catalog"), siteURL: new("https://blog.example.com/"), tags: []string{"Personal"}})
	follow(client, reader, followed{feedURL: "at://did:plc:publisher/site.standard.publication/3new", kind: "standardfeed", title: new("Unlinked Publication")})
	follow(client, reader, followed{feedURL: publication, kind: "standardfeed", catalog: new("Example Publication"), siteURL: new("https://publication.example.com/"), primary: true, tags: []string{"Publications"}})
	follow(client, reader, followed{feedURL: "https://another.example.com/feed", title: new("another Example"), tags: []string{"Reading"}})
	follow(client, client.Create(factories.User, func(u *models.User) { u.PublicFollowing = true }), followed{feedURL: "https://other.example.com/feed", title: new("A Stranger's Feed")})
	return client.WithHeader("Origin", otherSite)
}

const otherSite = "https://reader.example.com"

func assertCORS(t *testing.T, header http.Header) {
	t.Helper()
	if got := header.Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("Access-Control-Allow-Origin = %q, want *", got)
	}
}

func assertHeaders(t *testing.T, header http.Header, want map[string]string) {
	t.Helper()
	assertCORS(t, header)
	for key, value := range want {
		if got := header.Get(key); got != value {
			t.Errorf("%s = %q, want %q", key, got, value)
		}
	}
	for key := range header {
		if strings.HasPrefix(key, "Access-Control-") || slices.Contains(frameworkHeaders, key) {
			continue
		}
		if _, ok := want[key]; !ok {
			t.Errorf("unexpected header %s: %q; app/ sent only CORS, Content-Type and Cache-Control", key, header.Values(key))
		}
	}
}

var frameworkHeaders = []string{"Content-Length", "Date", "Vary", "X-Request-Id", "X-Frame-Options", "X-Content-Type-Options"}

func TestThePublicFollowingListIsByteCompatibleWithTheOldApp(t *testing.T) {
	client := publishedReader(t, true)

	for _, tc := range []struct {
		path, contentType, body string
	}{
		{"/user/did:plc:reader/following.json", "application/json", followingJSON},
		{"/user/did:plc:reader/following.json?tag=personal&excludeKind=youtube", "application/json", followingFilteredJSON},
		{"/user/did:plc:reader/following.json?kind=standardfeed&tag=nothing", "application/json", `{"did":"did:plc:reader","sources":[]}` + "\n"},
		{"/user/did:plc:reader/following.opml", "text/x-opml; charset=utf-8", followingOPML},
		{"/user/did:plc:reader/following.opml?folders=none&excludeKind=youtube", "text/x-opml; charset=utf-8", followingFlatOPML},
		{"/user/did:plc:reader/following.opml?tag=nothing", "text/x-opml; charset=utf-8", emptyFollowingOPML},
	} {
		t.Run(tc.path, func(t *testing.T) {
			res := client.Get(tc.path).AssertOK()
			if res.Body != tc.body {
				t.Errorf("body =\n%s\nwant\n%s", res.Body, tc.body)
			}
			assertHeaders(t, res.Header, map[string]string{"Content-Type": tc.contentType, "Cache-Control": "public, max-age=300"})
		})
	}
}

func TestThePublicFollowingListRejectsUnknownFiltersLikeTheOldApp(t *testing.T) {
	client := publishedReader(t, true)

	for path, message := range map[string]string{
		"/user/did:plc:reader/following.json?kind=podcast":     "kind must be one of rss, youtube, standardfeed",
		"/user/did:plc:reader/following.json?excludeKind=blog": "kind must be one of rss, youtube, standardfeed",
		"/user/did:plc:reader/following.json?primary=yes":      "primary must be true",
		"/user/did:plc:reader/following.json?recommended=yes":  "recommended must be true",
		"/user/did:plc:reader/following.opml?folders=flat":     "folders must be tags or none",
	} {
		res := client.Get(path).AssertBadRequest()
		if want := `{"code":"invalid_request","message":"` + message + `"}` + "\n"; res.Body != want {
			t.Errorf("%s body = %q, want %q", path, res.Body, want)
		}
		assertHeaders(t, res.Header, map[string]string{"Content-Type": "application/json"})
	}
}

func TestUnknownOptedOutAndInvalidReadersAllLookAbsent(t *testing.T) {
	client := publishedReader(t, false)

	for _, format := range []string{"json", "opml"} {
		for _, did := range []string{readerDID, "did:plc:stranger", "not-a-did"} {
			res := client.Get("/user/" + did + "/following." + format).AssertNotFound()
			if res.Body != notFoundJSON {
				t.Errorf("%s %s body = %q, want the same not_found envelope for every absent list", did, format, res.Body)
			}
			assertHeaders(t, res.Header, map[string]string{"Content-Type": "application/json"})
		}
	}
}

func TestThePublicFollowingListAnswersPreflightsAndSetsNoCookie(t *testing.T) {
	client := publishedReader(t, true)

	for _, format := range []string{"json", "opml"} {
		request := httptest.NewRequest(http.MethodOptions, "/user/did:plc:reader/following."+format, nil)
		request.Header.Set("Origin", otherSite)
		request.Header.Set("Access-Control-Request-Method", http.MethodGet)
		preflight := client.Do(request).AssertNoContent().AssertHeader("Access-Control-Allow-Methods", http.MethodGet)
		assertCORS(t, preflight.Header)
		client.Get("/user/did:plc:reader/following." + format).AssertOK().AssertCookieMissing("laravel_session").AssertHeaderMissing("Set-Cookie")
	}
}

func TestAReaderPublishesAndWithdrawsTheirList(t *testing.T) {
	client := newClient(t)
	reader, user, _ := tests.SignIn(t, client)
	other := client.Create(factories.User, func(u *models.User) { u.PublicFollowing = true })
	path := "/user/" + user.DID + "/following.json"

	reader.Get("/settings/export").AssertOK().AssertInertia("Settings/Export").AssertProp("publicFollowing", false)
	client.Get(path).AssertNotFound()

	visit(t, reader, http.MethodPut, "/settings/public-following", map[string]any{"enabled": true}).AssertRedirect("/settings/export")
	reloaded(t, client, reader, user).Get("/settings/export").AssertProp("publicFollowing", true)
	client.Get(path).AssertOK()

	visit(t, reader, http.MethodPut, "/settings/public-following", map[string]any{}).AssertRedirect("/settings/export").AssertInvalid("enabled")
	client.Get(path).AssertOK()

	visit(t, reloaded(t, client, reader, user), http.MethodPut, "/settings/public-following", map[string]any{"enabled": false}).AssertRedirect("/settings/export")
	client.Get(path).AssertNotFound()
	reloaded(t, client, reader, user).Get("/settings/general").AssertProp("publicFollowing", false)

	stranger, err := model.Find[models.User](client.Context(), other.ID)
	if err != nil || !stranger.PublicFollowing {
		t.Errorf("another reader's setting = %v, %v; toggling one reader's list changed someone else's", stranger.PublicFollowing, err)
	}
}

func TestGuestsCannotToggleAList(t *testing.T) {
	client := newClient(t)
	client.WithoutRedirects().Get("/settings/export").AssertRedirect("/login")
	res := visit(t, client, http.MethodPut, "/settings/public-following", map[string]any{"enabled": true})
	if !slices.Contains([]int{http.StatusFound, http.StatusSeeOther}, res.Status) {
		t.Errorf("guest toggle = %d, want a redirect to the login route", res.Status)
	}
	res.AssertRedirectToRoute("login")
}

func TestRecommendedKeepsOnlyTheSourcesOnTheReadersOwnRecommendations(t *testing.T) {
	client := publishedReader(t, true)
	reader, err := model.Query[models.User]().WhereEq("did", readerDID).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	titles := func(path string) []string {
		t.Helper()
		var list struct{ Sources []struct{ Title string } }
		if err := json.Unmarshal([]byte(client.Get(path).AssertOK().Body), &list); err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, s := range list.Sources {
			out = append(out, s.Title)
		}
		return out
	}
	const path = "/user/did:plc:reader/following.json?recommended=true"

	if got := titles(path); len(got) != 0 {
		t.Errorf("titles = %v, want none from a reader without recommendations", got)
	}

	client.Create(factories.Collection.For(client.Create(factories.User), "user"), func(c *models.Collection) {
		c.Items = db.NewJSON([]models.CollectionItem{{Kind: "rss", Key: "https://another.example.com/feed"}})
	})
	list := client.Create(factories.Collection.For(reader, "user"), func(c *models.Collection) {
		c.Items = db.NewJSON([]models.CollectionItem{
			{Kind: "rss", Key: "http://blog.example.com/feed.xml?a=1&b=2"},
			{Kind: "rss", Key: "https://www.youtube.com/feeds/videos.xml?channel_id=UCaaaaaaaaaaaaaaaaaaaaaa"},
			{Kind: "standardfeed", Key: publication},
			{Kind: "rss", Key: "https://other.example.com/feed"},
		})
	})
	if got, want := titles(path), []string{`Example & "Blog" <1>`, "Example Channel", "Example Publication"}; !slices.Equal(got, want) {
		t.Errorf("titles = %v, want %v: the reader's recommended sources they follow, whatever the scheme, and nobody else's", got, want)
	}
	if got, want := titles(path+"&excludeKind=youtube"), []string{`Example & "Blog" <1>`, "Example Publication"}; !slices.Equal(got, want) {
		t.Errorf("titles = %v, want %v combined with the other filters", got, want)
	}

	if _, err := db.Table("collections").WhereEq("id", list.ID).Update(client.Context(), db.Values{"hidden_at": time.Now()}); err != nil {
		t.Fatal(err)
	}
	if got := titles(path); len(got) != 0 {
		t.Errorf("titles = %v, want none once Morgenblau hid the list", got)
	}
}
