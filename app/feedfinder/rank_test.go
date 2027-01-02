package feedfinder

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

const (
	twoFeeds = `<html><head>
<link rel="alternate" type="application/rss+xml" title="Extras" href="/extras.xml">
<link rel="alternate" type="application/rss+xml" title="Posts" href="/posts.xml">
</head><body>` + listingPosts + `</body></html>`
	jsonFeedOnly = `<html><head><link rel="alternate" type="application/json" href="/feed.json"></head><body>` + listingPosts + `</body></html>`
)

func TestResolve_AHangingFeedDoesNotHoldUpTheOthers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		posts := rssPage("Example Publication", "https://blog.example.com/posts/first", "https://blog.example.com/posts/second")
		finder := New(&http.Client{Transport: waitingTransport(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/":
				return resp(twoFeeds, "text/html"), nil
			case "/posts.xml":
				return resp(posts.body, posts.contentType), nil
			}
			<-r.Context().Done()
			return nil, r.Context().Err()
		})})

		started := time.Now()
		cands, err := finder.Resolve(context.Background(), "https://blog.example.com/")
		if err != nil {
			t.Fatal(err)
		}
		if len(cands) != 2 || cands[0].FeedURL != "https://blog.example.com/posts.xml" {
			t.Errorf("found %+v, want the feed that answered first and both listed", cands)
		}
		if waited := time.Since(started); waited > 3*time.Second {
			t.Errorf("waited %s for a feed that never answers", waited)
		}
	})
}

type waitingTransport func(*http.Request) (*http.Response, error)

func (w waitingTransport) RoundTrip(r *http.Request) (*http.Response, error) { return w(r) }

func TestResolve_AHugeFeedIsRankedByItsNewestPosts(t *testing.T) {
	const posts = 4000
	filler := strings.Repeat("All of the text of the post. ", 60)
	for format, feed := range map[string]struct{ open, item, end string }{
		"rss":  {`<rss version="2.0"><channel><title>Example Publication</title>`, `<item><title>Post</title><link>%s</link><description>%s</description></item>`, `</channel></rss>`},
		"rdf":  {`<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#" xmlns="http://purl.org/rss/1.0/"><channel><title>Example Publication</title></channel>`, `<item><title>Post</title><link>%s</link><description>%s</description></item>`, `</rdf:RDF>`},
		"atom": {`<feed xmlns="http://www.w3.org/2005/Atom"><title>Example Publication</title>`, `<entry><title>Post</title><link href="%s"/><summary>%s</summary></entry>`, `</feed>`},
	} {
		t.Run(format, func(t *testing.T) {
			var huge strings.Builder
			huge.WriteString(feed.open)
			for i := range posts {
				link := fmt.Sprintf("https://blog.example.com/posts/old-%d", i)
				if i < 2 {
					link = "https://blog.example.com/posts/" + []string{"first", "second"}[i]
				}
				fmt.Fprintf(&huge, feed.item, link, filler)
			}
			huge.WriteString(feed.end)
			read := &countingReader{Reader: strings.NewReader(huge.String())}
			finder := New(&http.Client{Transport: roundTripperFunc(func(r *http.Request) *http.Response {
				switch r.URL.Path {
				case "/":
					return resp(twoFeeds, "text/html")
				case "/posts.xml":
					answer := resp("", "application/xml")
					answer.Body = io.NopCloser(read)
					return answer
				}
				extras := rssPage("Example Extras", "https://blog.example.com/posts/first")
				return resp(extras.body, extras.contentType)
			})})

			cands, err := finder.Resolve(context.Background(), "https://blog.example.com/")
			if err != nil {
				t.Fatal(err)
			}
			if len(cands) != 2 || cands[0].FeedURL != "https://blog.example.com/posts.xml" {
				t.Errorf("found %+v, want the huge main feed first", cands)
			}
			if read.bytes > 600<<10 {
				t.Errorf("read %d KB of a %d KB feed to rank it", read.bytes>>10, huge.Len()>>10)
			}
		})
	}
}

type countingReader struct {
	io.Reader
	bytes int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.Reader.Read(p)
	c.bytes += n
	return n, err
}

func TestResolve_AnAdvertisedJSONLinkIsDroppedOnlyWhenItIsKnownToBeNoFeed(t *testing.T) {
	const feed = `{"version":"https://jsonfeed.org/version/1.1","title":"Example Publication","items":[]}`
	for name, tc := range map[string]struct {
		answer page
		kept   bool
	}{
		"a JSON Feed":            {page{contentType: "application/json", body: feed}, true},
		"a server that is down":  {page{status: http.StatusServiceUnavailable, body: "busy"}, true},
		"a server under load":    {page{status: http.StatusTooManyRequests, body: "slow down"}, true},
		"a feed too big to read": {page{contentType: "application/json", body: strings.TrimSuffix(feed, "}") + `,"pad":"` + strings.Repeat("x", maxFeedSniffBytes) + `"}`}, true},
		"page data":              {page{contentType: "application/json", body: `{"id":1}`}, false},
		"a closed API":           {page{status: http.StatusUnauthorized, contentType: "application/json", body: `{"code":"rest_forbidden"}`}, false},
		"a missing page":         {page{status: http.StatusNotFound, body: "no"}, false},
		"a web page":             {page{contentType: "text/html", body: "<html></html>"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			srv := newSiteServer(t, map[string]page{"/blog": htmlPage(jsonFeedOnly), "/feed.json": tc.answer})
			cands, err := discoverFinder().Resolve(context.Background(), srv.URL+"/blog")
			if err != nil {
				t.Fatal(err)
			}
			if kept := len(cands) == 1; kept != tc.kept {
				t.Errorf("found %+v, want it kept: %v", cands, tc.kept)
			}
		})
	}
}

func TestResolve_PastedJSONIsAFeedOnlyWhenItSaysSo(t *testing.T) {
	for _, contentType := range []string{"application/json", "text/plain"} {
		srv := newSiteServer(t, map[string]page{
			"/data.json": {contentType: contentType, body: `{"id":1,"title":"Example Publication"}`},
			"/feed.json": {contentType: contentType, body: `{"version":"https://jsonfeed.org/version/1.1","title":"Example Publication","items":[]}`},
		})
		if got := resolveOne(t, srv.URL+"/feed.json"); got.Title != "Example Publication" {
			t.Errorf("the JSON Feed sent as %s is %+v", contentType, got)
		}
		cands, err := discoverFinder().Resolve(context.Background(), srv.URL+"/data.json")
		if err != nil {
			t.Fatal(err)
		}
		if len(cands) != 0 {
			t.Errorf("data sent as %s was offered as a feed: %+v", contentType, cands)
		}
	}
}

func TestResolve_AHugeFeedThatQuotesFeedCodeIsStillAFeed(t *testing.T) {
	const quote = `<![CDATA[A feed looks like this: <rss><channel><item></item></channel></rss> %s]]>`
	filler := strings.Repeat("All of the text of the post. ", 60)
	for name, feed := range map[string]struct{ open, item, end string }{
		"rss":  {`<rss version="2.0"><channel><title>Example Publication</title>`, `<item><title>Post</title><link>https://blog.example.com/posts/%s</link><description>` + quote + `</description></item>`, `</channel></rss>`},
		"atom": {`<feed xmlns="http://www.w3.org/2005/Atom"><title>Example Publication</title>`, `<entry><title>Post</title><link href="https://blog.example.com/posts/%s"/><summary>` + quote + `</summary></entry>`, `</feed>`},
	} {
		t.Run(name, func(t *testing.T) {
			var huge strings.Builder
			huge.WriteString(feed.open)
			fmt.Fprintf(&huge, feed.item, "first", filler)
			fmt.Fprintf(&huge, feed.item, "second", strings.Repeat(filler, 600))
			huge.WriteString(feed.end)
			srv := newSiteServer(t, map[string]page{
				"/blog":     htmlPage(`<html><body>` + listingPosts + `</body></html>`),
				"/feed.xml": {contentType: "application/xml", body: huge.String()},
			})
			if got := resolveOne(t, srv.URL+"/blog"); got.FeedURL != srv.URL+"/feed.xml" {
				t.Errorf("found %q, want the blog's feed", got.FeedURL)
			}
		})
	}
}

func TestResolve_PageOrderDecidesWhenAFeedDoesNotAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const page = `<html><head>
<link rel="alternate" type="application/rss+xml" title="Posts" href="/posts.xml">
<link rel="alternate" type="application/rss+xml" title="Podcast" href="/podcast.xml">
</head><body><h1>Hello</h1></body></html>`
		const podcast = `<rss version="2.0"><channel><title>Example Podcast</title><item><title>One</title><link>https://blog.example.com/episodes/one</link><pubDate>2026-04-02T09:00:00Z</pubDate></item></channel></rss>`
		finder := New(&http.Client{Transport: waitingTransport(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/":
				return resp(page, "text/html"), nil
			case "/podcast.xml":
				return resp(podcast, "application/rss+xml"), nil
			}
			<-r.Context().Done()
			return nil, r.Context().Err()
		})})
		cands, err := finder.Resolve(context.Background(), "https://blog.example.com/")
		if err != nil {
			t.Fatal(err)
		}
		if len(cands) != 2 || cands[0].Title != "Posts" {
			t.Errorf("found %+v, want the order of the page", cands)
		}
	})
}
