package cutover_test

import (
	"os"
	"strings"
	"testing"

	"github.com/mmcdole/gofeed"
	"go.laravel.com/webtest"

	"app/tests"
)

func writeFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o600)
}

func TestTheImportedPublicFollowingListIsServed(t *testing.T) {
	client := imported(t)

	client.Get("/user/"+readerDID+"/following.json").
		AssertOK().
		AssertJSONPath("did", readerDID).
		AssertJSONCount("sources", 2).
		AssertJSONFragment(map[string]any{"title": "My Blog", "feedUrl": blogFeed, "tags": []string{"Personal", "Reading"}, "primary": true}).
		AssertJSONFragment(map[string]any{"feedUrl": generatedFeed})
	client.Get("/user/" + neighbourDID + "/following.json").AssertNotFound()
}

func TestTheImportedGeneratedFeedIsServedAtBothPaths(t *testing.T) {
	client := imported(t).NewBrowser()

	for _, path := range []string{"/feed/", "/web/"} {
		res := client.Get(path+webSourceID).
			AssertOK().
			AssertHeader("Content-Type", "application/rss+xml; charset=utf-8").
			AssertHeader("Last-Modified", "Wed, 18 Nov 2026 10:00:00 GMT")
		feed, err := gofeed.NewParser().ParseString(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if feed.Title != "Example News" || len(feed.Items) != 2 || feed.Items[0].Link != "https://news.example.com/posts/dated" || feed.Items[0].PublishedParsed == nil || feed.Items[1].PublishedParsed != nil {
			t.Errorf("%s%s = %+v", path, webSourceID, feed)
		}
	}
}

func TestTheImportedReaderSeesTheirNewsletterSourceAfterSigningIn(t *testing.T) {
	client := imported(t)
	pds := tests.NewPDS(t)
	pds.Install(client)
	signedIn := pds.SignIn(t, client, reader(t, client, readerDID))

	signedIn.Get("/sources/newsletters/"+weeklySource).
		AssertOK().
		AssertInertia("Sources/Newsletter").
		AssertProp("auth.user.newsletterAddress", readerLocalPart+"@"+newsletterDomain).
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Scope("source", func(source *webtest.JSON) {
				source.Equals("title", "Example Weekly").
					Equals("status", "active").
					Equals("canUnsubscribe", true).
					Equals("latestEntrySlug", "nlWeekly01").
					Etc()
			}).Etc()
		})
	asset := signedIn.Get("/api/newsletter-assets/" + assetToken).AssertOK()
	if !strings.HasPrefix(asset.Body, "\x89PNG") {
		t.Errorf("inline asset body = %q", asset.Body)
	}
	neighbour := pds.SignIn(t, client, reader(t, client, neighbourDID))
	neighbour.Get("/sources/newsletters/" + weeklySource).AssertNotFound()
	neighbour.Get("/api/newsletter-assets/" + assetToken).AssertNotFound()
}
