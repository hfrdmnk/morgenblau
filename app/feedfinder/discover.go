package feedfinder

import (
	"bytes"
	"cmp"
	"context"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/mmcdole/gofeed"
	"go.laravel.com/task"

	"app/postkey"
	"app/safehttp"
)

const (
	probeConcurrency = 4
	probeBudget      = 10 * time.Second
	maxHintProbes    = 12
	newestItemsBytes = 512 << 10
	minListingPosts  = 2
)

var (
	listingFeedPaths  = []string{"/rss.xml", "/feed", "/feed.xml", "/atom.xml", "/index.xml", "/rss"}
	rootOnlyFeedPaths = []string{"/feed/", "/blog/rss.xml", "/news/rss.xml"}
)

var feedWord = regexp.MustCompile(`(?i)(?:^|[^a-z])(?:rss|atom|feeds?)(?:[^a-z]|$)`)

type probeSource int

const (
	fromPage probeSource = iota
	fromPath
)

type probe struct {
	url    string
	source probeSource
}

type probedFeed struct {
	probe
	finalURL    string
	contentType string
	title       string
	itemKeys    map[string]struct{}
	itemHosts   map[string]struct{}
	comments    bool
	notAFeed    bool
	newestFirst []time.Time
}

func (f *Finder) discoverFeed(ctx context.Context, doc *goquery.Document, base *url.URL, listingReadable bool, probed map[string]*probedFeed) (found *Candidate, sure bool) {
	ctx, cancel := context.WithTimeout(ctx, probeBudget)
	defer cancel()

	lang := safehttp.LanguageTag(doc.Find("html").First().AttrOr("lang", ""))
	feeds := f.probeAll(ctx, feedProbes(doc, base), lang, probed)
	if len(feeds) == 0 {
		return nil, false
	}

	feeds = slices.DeleteFunc(feeds, func(p *probedFeed) bool { return p.comments })
	if len(feeds) == 0 {
		return nil, false
	}
	overlap := overlapWith(listingLinkKeys(doc, base))
	fitsBetter := byFit(doc, base, feeds)
	best := slices.MinFunc(feeds, func(a, b *probedFeed) int {
		return cmp.Or(
			fitsBetter(a, b),
			cmp.Compare(a.source, b.source),
			byNewest(a, b),
			cmp.Compare(len(a.finalURL), len(b.finalURL)),
			strings.Compare(a.finalURL, b.finalURL),
		)
	})
	guessedFeedOfAnotherStream := listingReadable && best.source == fromPath && len(best.itemKeys) > 0 && overlap(best) == 0 &&
		contentLinks(doc, base, best.itemHosts) >= minListingPosts
	if guessedFeedOfAnotherStream {
		return nil, false
	}
	return &Candidate{
		FeedURL:     best.finalURL,
		Title:       best.title,
		ContentType: best.contentType,
		SiteURL:     base.String(),
	}, best.source == fromPage || overlap(best) > 0
}

func feedProbes(doc *goquery.Document, base *url.URL) []probe {
	var out []probe
	seen := map[string]struct{}{}
	add := func(href string, source probeSource) {
		abs, err := base.Parse(strings.TrimSpace(href))
		if err != nil || (abs.Scheme != "http" && abs.Scheme != "https") || abs.Host == "" {
			return
		}
		abs.Fragment = ""
		key := abs.String()
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		out = append(out, probe{url: key, source: source})
	}

	for _, href := range feedHints(doc) {
		if len(out) == maxHintProbes {
			break
		}
		add(href, fromPage)
	}
	origin := &url.URL{Scheme: base.Scheme, Host: base.Host}
	if dir := strings.TrimSuffix(base.Path, "/"); dir != "" {
		for _, p := range listingFeedPaths {
			add(origin.String()+dir+p, fromPath)
		}
	}
	for _, p := range slices.Concat(listingFeedPaths, rootOnlyFeedPaths) {
		add(origin.String()+p, fromPath)
	}
	return out
}

func feedHints(doc *goquery.Document) []string {
	var out []string
	doc.Find("meta[name][content]").Each(func(_ int, s *goquery.Selection) {
		if strings.EqualFold(strings.TrimSpace(s.AttrOr("name", "")), "rss-feed") {
			out = append(out, s.AttrOr("content", ""))
		}
	})
	doc.Find("link[href]").Each(func(_ int, s *goquery.Selection) {
		rel := strings.Fields(strings.ToLower(s.AttrOr("rel", "")))
		href := s.AttrOr("href", "")
		switch {
		case slices.Contains(rel, "feed"):
			out = append(out, href)
		case slices.ContainsFunc(rel, func(r string) bool { return r == "alternate" || strings.Contains(r, "icon") }) &&
			feedWord.MatchString(href+" "+s.AttrOr("title", "")):
			out = append(out, href)
		}
	})
	doc.Find("a[href]").Each(func(_ int, s *goquery.Selection) {
		href := s.AttrOr("href", "")
		if feedWord.MatchString(href) || feedWord.MatchString(anchorLabel(s)) {
			out = append(out, href)
		}
	})
	return out
}

func anchorLabel(a *goquery.Selection) string {
	parts := []string{a.Text(), a.AttrOr("title", ""), a.AttrOr("aria-label", ""), a.AttrOr("class", "")}
	a.Find("[alt], [title], [aria-label], [class], img[src]").Each(func(_ int, s *goquery.Selection) {
		for _, attr := range []string{"alt", "title", "aria-label", "class", "src"} {
			parts = append(parts, s.AttrOr(attr, ""))
		}
	})
	return strings.Join(parts, " ")
}

func (f *Finder) probeAll(ctx context.Context, probes []probe, lang string, probed map[string]*probedFeed) []*probedFeed {
	results := make([]*probedFeed, len(probes))
	var fresh []int
	for i, p := range probes {
		if prev, done := probed[p.url]; done {
			if prev != nil {
				reused := *prev
				reused.probe = p
				results[i] = &reused
			}
			continue
		}
		fresh = append(fresh, i)
	}
	_ = task.Each(ctx, fresh, probeConcurrency, func(ctx context.Context, i int) error {
		results[i] = f.probeFeed(ctx, probes[i], lang)
		return nil
	})
	for i, p := range probes {
		if _, done := probed[p.url]; !done {
			probed[p.url] = results[i]
			if results[i] != nil && !results[i].notAFeed {
				probed[results[i].finalURL] = results[i]
			}
		}
	}

	var out []*probedFeed
	seen := map[string]struct{}{}
	for _, r := range results {
		if r == nil || r.notAFeed {
			continue
		}
		if _, dup := seen[r.finalURL]; dup {
			continue
		}
		seen[r.finalURL] = struct{}{}
		out = append(out, r)
	}
	return out
}

func (f *Finder) probeFeed(ctx context.Context, p probe, lang string) *probedFeed {
	req, err := newGET(ctx, p.url)
	if err != nil {
		return nil
	}
	if lang != "" {
		req.Header.Set("Accept-Language", lang)
	}
	resp, err := f.client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if mayRecover := resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests; mayRecover {
			return nil
		}
		return &probedFeed{notAFeed: true}
	}
	parsed, known := readFeed(resp.Body)
	if !known {
		return nil
	}
	if parsed == nil || isOtherJSON(parsed) {
		return &probedFeed{notAFeed: true}
	}

	final := finalURL(resp, req.URL)
	keys := make(map[string]struct{}, len(parsed.Items))
	hosts := map[string]struct{}{}
	comments := 0
	var dates []time.Time
	for _, item := range parsed.Items {
		if item == nil {
			continue
		}
		var published time.Time
		if item.PublishedParsed != nil {
			published = *item.PublishedParsed
		}
		dates = append(dates, published)
		if abs, err := final.Parse(strings.TrimSpace(item.Link)); err == nil && abs.Host != "" {
			keys[linkKey(abs)] = struct{}{}
			hosts[linkHost(abs)] = struct{}{}
			if commentAnchor.MatchString(abs.Fragment) {
				comments++
			}
		}
	}
	slices.SortFunc(dates, func(a, b time.Time) int { return b.Compare(a) })
	return &probedFeed{
		probe:       p,
		finalURL:    final.String(),
		contentType: mediaType(resp),
		title:       strings.TrimSpace(parsed.Title),
		itemKeys:    keys,
		itemHosts:   hosts,
		comments:    comments > 0 && comments == len(dates),
		newestFirst: dates,
	}
}

func readFeed(body io.Reader) (feed *gofeed.Feed, known bool) {
	read, err := io.ReadAll(io.LimitReader(body, newestItemsBytes))
	if err != nil {
		return nil, false
	}
	if len(read) == newestItemsBytes {
		if newest, err := gofeed.NewParser().Parse(bytes.NewReader(throughLastItem(read))); err == nil {
			return newest, true
		}
		rest, err := io.ReadAll(io.LimitReader(body, maxFeedSniffBytes-newestItemsBytes))
		if err != nil {
			return nil, false
		}
		read = append(read, rest...)
	}
	feed, err = gofeed.NewParser().Parse(bytes.NewReader(read))
	if err != nil {
		tooBigToRead := len(read) == maxFeedSniffBytes
		return nil, !tooBigToRead
	}
	return feed, true
}

func throughLastItem(start []byte) []byte {
	for _, format := range []struct{ root, lastItem, end string }{
		{"<rdf:RDF", "</item>", "</rdf:RDF>"}, {"<rss", "</item>", "</channel></rss>"}, {"<feed", "</entry>", "</feed>"},
	} {
		if last := bytes.LastIndex(start, []byte(format.lastItem)); last >= 0 && bytes.Contains(start, []byte(format.root)) {
			return slices.Concat(start[:last+len(format.lastItem)], []byte(format.end))
		}
	}
	return start
}

func isOtherJSON(f *gofeed.Feed) bool {
	return f.FeedType == "json" && !strings.Contains(f.FeedVersion, "jsonfeed.org")
}

func listingLinkKeys(doc *goquery.Document, base *url.URL) map[string]struct{} {
	keys := map[string]struct{}{}
	doc.Find("a[href]").Each(func(_ int, s *goquery.Selection) {
		if abs, err := base.Parse(strings.TrimSpace(s.AttrOr("href", ""))); err == nil && abs.Host != "" {
			keys[linkKey(abs)] = struct{}{}
		}
	})
	return keys
}

func contentLinks(doc *goquery.Document, base *url.URL, hosts map[string]struct{}) int {
	n := 0
	doc.Find("a[href]").Each(func(_ int, s *goquery.Selection) {
		if s.Closest("nav, header, footer, [role=navigation]").Length() > 0 {
			return
		}
		abs, err := base.Parse(strings.TrimSpace(s.AttrOr("href", "")))
		if err != nil || strings.Trim(abs.Path, "/") == "" {
			return
		}
		if _, ok := hosts[linkHost(abs)]; ok {
			n++
		}
	})
	return n
}

func linkKey(u *url.URL) string {
	untracked := *u
	postkey.StripTracking(&untracked)
	return postkey.FromURL(&untracked)
}

func linkHost(u *url.URL) string { return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") }
