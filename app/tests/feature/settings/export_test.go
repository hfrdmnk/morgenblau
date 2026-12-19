package settings_test

import (
	"strings"
	"testing"

	"app/lexicon"
	"app/models"
	"app/tests"
)

const exportedOPML = `<?xml version="1.0" encoding="UTF-8"?>
<opml version="2.0">
  <head>
    <title>Morgenblau sources</title>
  </head>
  <body>
    <outline text="https://untitled.example.com/rss" title="https://untitled.example.com/rss" type="rss" xmlUrl="https://untitled.example.com/rss"></outline>
    <outline text="Personal">
      <outline text="Example &amp; &#34;Blog&#34; &lt;1&gt;" title="Example &amp; &#34;Blog&#34; &lt;1&gt;" type="rss" xmlUrl="https://blog.example.com/feed.xml?a=1&amp;b=2" htmlUrl="https://blog.example.com/"></outline>
    </outline>
    <outline text="Reading">
      <outline text="Example &amp; &#34;Blog&#34; &lt;1&gt;" title="Example &amp; &#34;Blog&#34; &lt;1&gt;" type="rss" xmlUrl="https://blog.example.com/feed.xml?a=1&amp;b=2" htmlUrl="https://blog.example.com/"></outline>
    </outline>
    <outline text="Video">
      <outline text="Example Channel" title="Example Channel" type="rss" xmlUrl="https://www.youtube.com/feeds/videos.xml?channel_id=UCaaaaaaaaaaaaaaaaaaaaaa" htmlUrl="https://www.youtube.com/channel/UCaaaaaaaaaaaaaaaaaaaaaa"></outline>
    </outline>
  </body>
</opml>
`

const emptyExportOPML = `<?xml version="1.0" encoding="UTF-8"?>
<opml version="2.0">
  <head>
    <title>Morgenblau sources</title>
  </head>
  <body></body>
</opml>
`

func rssSource(feedURL, siteURL string) map[string]any {
	source := map[string]any{"$type": lexicon.SourceRSS, "feedUrl": feedURL}
	if siteURL != "" {
		source["siteUrl"] = siteURL
	}
	return source
}

func TestTheOPMLExportIsByteCompatibleWithTheOldApp(t *testing.T) {
	client := newClient(t)
	reader, _, pds := tests.SignIn(t, client)
	pds.Put(lexicon.Subscription, "3a", map[string]any{"source": rssSource("https://blog.example.com/feed.xml?a=1&b=2", "https://blog.example.com/"), "title": `Example & "Blog" <1>`, "tags": []any{"Personal", "Reading"}, "createdAt": "2026-01-01T00:00:00Z"})
	pds.Put(lexicon.Subscription, "3b", map[string]any{"source": map[string]any{"$type": lexicon.SourceStandard, "publication": publication}, "createdAt": "2026-01-01T00:00:00Z"})
	pds.Put(lexicon.Subscription, "3c", map[string]any{"source": rssSource("https://untitled.example.com/rss", ""), "createdAt": "2026-01-01T00:00:00Z"})
	pds.Put(lexicon.Subscription, "3d", map[string]any{"source": rssSource("https://www.youtube.com/feeds/videos.xml?channel_id=UCaaaaaaaaaaaaaaaaaaaaaa", "https://www.youtube.com/channel/UCaaaaaaaaaaaaaaaaaaaaaa"), "title": "Example Channel", "tags": []any{"Video"}, "createdAt": "2026-01-01T00:00:00Z"})

	res := reader.Get("/settings/export.opml").AssertOK().
		AssertHeader("Content-Type", "text/x-opml; charset=utf-8").
		AssertDownload("morgenblau.opml")
	if res.Body != exportedOPML {
		t.Errorf("export =\n%s\nwant\n%s", res.Body, exportedOPML)
	}
	if len(pds.Commits()) != 0 {
		t.Errorf("export committed %v", pds.Commits())
	}
}

func TestAPrivateReadersExportListsTheSourcesInTheirSpace(t *testing.T) {
	client := newClient(t)
	reader, _, pds := tests.SignIn(t, client, func(u *models.User) { u.Storage = new(models.StoragePrivate) })
	pds.KeepPrivate()
	pds.PutSpace(lexicon.Subscription, "3a", map[string]any{"source": rssSource("https://private.example.com/feed.xml", ""), "title": "Private Example", "createdAt": "2026-01-01T00:00:00Z"})

	body := reader.Get("/settings/export.opml").AssertOK().Body

	if !strings.Contains(body, `xmlUrl="https://private.example.com/feed.xml"`) {
		t.Errorf("export =\n%s\nwant the source kept in the reader's space", body)
	}
}

func TestAnEmptyExportIsAnEmptyOPMLDocument(t *testing.T) {
	client := newClient(t)
	reader, _, _ := tests.SignIn(t, client)

	if body := reader.Get("/settings/export.opml").AssertOK().Body; body != emptyExportOPML {
		t.Errorf("export =\n%s\nwant\n%s", body, emptyExportOPML)
	}
}

func TestTheExportReportsAnUnreachablePDS(t *testing.T) {
	client := newClient(t)
	reader, _, pds := tests.SignIn(t, client)
	pds.Close()

	reader.Get("/settings/export.opml").AssertStatus(502).AssertExactJSON(map[string]string{"code": "upstream_error", "message": "Could not read the subscriptions in your account. Try again."})
}

func TestAGuestsExportDownloadGetsTheSessionEndedEnvelope(t *testing.T) {
	newClient(t).WithoutRedirects().Get("/settings/export.opml").AssertUnauthorized().
		AssertExactJSON(map[string]string{"code": "unauthenticated", "message": "Your session ended. Sign in again."})
}
