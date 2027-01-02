package webfeed

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/PuerkitoBio/goquery"
	"go.laravel.com/task"
	"golang.org/x/net/html"

	"app/postkey"
)

const maxTimesOnOnePost = 2

type articleInfo struct {
	url        string
	ok         bool
	ogTitle    string
	h1         string
	siteName   string
	published  time.Time
	isArticle  bool
	page       *pageDoc
	lists      [][]string
	prose      int
	otherPosts int
	ownTitle   string
}

func (s *session) article(ctx context.Context, rawURL string) *articleInfo {
	info := &articleInfo{url: rawURL}
	r := s.fetchOnce(ctx, rawURL, maxArticleBody)
	if r.err != nil || r.status >= 400 || !r.isHTML() || isChallenge(r.body) {
		return info
	}
	p, err := parsePage(r.body, r.url)
	if err != nil {
		return info
	}
	info.ok, info.page = true, p
	defer func() { info.page = nil }()
	doc := p.doc
	meta := func(names ...string) string {
		for _, n := range names {
			for _, attrName := range []string{"property", "name", "itemprop"} {
				if v, ok := doc.Find(`meta[` + attrName + `="` + n + `"]`).First().Attr("content"); ok && strings.TrimSpace(v) != "" {
					return strings.TrimSpace(v)
				}
			}
		}
		return ""
	}
	info.ogTitle = collapse(meta("og:title", "twitter:title"))
	info.siteName = collapse(meta("og:site_name", "application-name"))
	info.h1 = collapse(doc.Find("h1").First().Text())
	ogType := strings.ToLower(meta("og:type"))
	info.isArticle = strings.Contains(ogType, "article") || ogType == "blog" || doc.Find("article").Length() == 1
	if t, ok := parseDateAttr(meta("article:published_time", "og:published_time", "datePublished", "pubdate", "publish-date", "publish_date", "date", "dc.date.issued", "DC.date.issued", "sailthru.date", "parsely-pub-date")); ok {
		info.published = t
	}
	doc.Find(`script[type="application/ld+json"]`).EachWithBreak(func(_ int, sel *goquery.Selection) bool {
		var v any
		if json.Unmarshal([]byte(sel.Text()), &v, jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true)) != nil {
			return true
		}
		if reArticleType.MatchString(sel.Text()) {
			info.isArticle = true
		}
		if info.published.IsZero() {
			if d, ok := parseDateAttr(findJSONLD(v, "datePublished")); ok {
				info.published = d
			}
		}
		return true
	})
	if times := doc.Find("time[datetime]"); info.published.IsZero() && times.Length() <= maxTimesOnOnePost {
		scope := doc.Find("article time[datetime], main time[datetime]").First()
		if scope.Length() == 0 {
			scope = times.First()
		}
		if v, ok := scope.Attr("datetime"); ok {
			if d, ok := parseDateAttr(v); ok {
				info.published = d
			}
		}
	}
	if !info.isArticle && info.published.IsZero() {
		info.summarizeLists()
	}
	return info
}

func (a *articleInfo) summarizeLists() {
	self, own := postkey.URL(a.url), URLTemplate(a.url)
	for _, c := range a.page.clusters() {
		if c.sideList() {
			continue
		}
		var ts []string
		otherShape := 0
		for _, e := range c.entries {
			if postkey.URL(e.URL) != self {
				t := URLTemplate(e.URL)
				ts = append(ts, t)
				if !matchTemplate(own, t) {
					otherShape++
				}
			}
		}
		a.lists = append(a.lists, ts)
		if c.navShare < 0.5 && c.taxShare < 0.5 {
			a.otherPosts = max(a.otherPosts, otherShape)
		}
	}
	a.page.doc.Find("p").Each(func(_ int, sel *goquery.Selection) {
		if sel.Closest("a").Length() == 0 && sel.Find("a").Length() == 0 {
			a.prose += len(collapse(sel.Text()))
		}
	})
}

var reArticleType = regexp.MustCompile(`"@type"\s*:\s*\[?\s*"[A-Za-z]*(Article|Posting)"`)

func findJSONLD(v any, key string) string {
	switch x := v.(type) {
	case map[string]any:
		if s, ok := x[key].(string); ok {
			return s
		}
		if arr, ok := x[key].([]any); ok && len(arr) > 0 {
			if s, ok := arr[0].(string); ok {
				return s
			}
		}
		for _, k := range []string{"@graph", "mainEntity", "mainEntityOfPage"} {
			if s := findJSONLD(x[k], key); s != "" {
				return s
			}
		}
	case []any:
		for _, e := range x {
			if s := findJSONLD(e, key); s != "" {
				return s
			}
		}
	}
	return ""
}

func (a *articleInfo) isHub(template string) bool {
	if !a.ok || a.isArticle || !a.published.IsZero() {
		return false
	}
	biggest := 0
	for _, ts := range a.lists {
		n := 0
		for _, t := range ts {
			if matchTemplate(template, t) {
				n++
			}
		}
		biggest = max(biggest, n)
	}
	return biggest >= 6 && (biggest >= 12 || a.prose < 1500)
}

func (s *session) fetchArticles(ctx context.Context, urls []string) map[string]*articleInfo {
	out := make(map[string]*articleInfo, len(urls))
	var missing []string
	for _, u := range urls {
		s.mu.Lock()
		cached, ok := s.articles[u]
		s.mu.Unlock()
		if ok {
			out[u] = cached
			continue
		}
		missing = append(missing, u)
	}
	var mu sync.Mutex
	_ = task.Each(ctx, missing, maxArticleConcurrency, func(ctx context.Context, u string) error {
		info := s.article(ctx, u)
		mu.Lock()
		out[u] = info
		mu.Unlock()
		s.mu.Lock()
		s.articles[u] = info
		s.mu.Unlock()
		return nil
	})
	cleanArticleTitles(out)
	return out
}

var titleSeparators = []string{" | ", " – ", " — ", " - ", " · ", " :: ", " • ", " « ", " » "}

func cleanArticleTitles(infos map[string]*articleInfo) {
	affixes := map[string]int{}
	split := func(t string) (head, tail string, ok bool) {
		best := -1
		sep := ""
		for _, s := range titleSeparators {
			if i := strings.LastIndex(t, s); i > best {
				best, sep = i, s
			}
		}
		if best <= 0 {
			return t, "", false
		}
		return t[:best], t[best+len(sep):], true
	}
	splitFirst := func(t string) (head, tail string, ok bool) {
		best := len(t)
		sep := ""
		for _, s := range titleSeparators {
			if i := strings.Index(t, s); i >= 0 && i < best {
				best, sep = i, s
			}
		}
		if sep == "" {
			return t, "", false
		}
		return t[:best], t[best+len(sep):], true
	}
	for _, info := range infos {
		if _, tail, ok := split(info.ogTitle); ok {
			affixes[strings.ToLower(tail)]++
		}
		if head, _, ok := splitFirst(info.ogTitle); ok {
			affixes[strings.ToLower(head)]++
		}
		if _, _, ok := split(info.ogTitle); !ok && info.ogTitle != "" {
			affixes[strings.ToLower(info.ogTitle)]++
		}
	}
	for _, info := range infos {
		t := info.ogTitle
		if t == "" {
			t = info.h1
		}
		site := strings.ToLower(info.siteName)
		if head, tail, ok := split(t); ok && (affixes[strings.ToLower(tail)] >= 2 || strings.EqualFold(tail, site)) {
			t = head
		} else if head, tail, ok := splitFirst(t); ok && (affixes[strings.ToLower(head)] >= 2 || strings.EqualFold(head, site)) {
			t = tail
		}
		info.ownTitle = strings.TrimSpace(t)
	}
	seen := map[string]int{}
	for _, info := range infos {
		if info.ownTitle != "" {
			seen[strings.ToLower(info.ownTitle)]++
		}
	}
	for _, info := range infos {
		if seen[strings.ToLower(info.ownTitle)] >= 2 {
			info.ownTitle = ""
		}
	}
}

func titleSimilarity(a, b string) float64 {
	ta, tb := titleTokens(a), titleTokens(b)
	if len(ta) == 0 || len(tb) == 0 {
		return 0
	}
	if len(ta) > len(tb) {
		ta, tb = tb, ta
	}
	set := map[string]bool{}
	for _, t := range tb {
		set[t] = true
	}
	hit := 0
	for _, t := range ta {
		if set[t] {
			hit++
		}
	}
	return float64(hit) / float64(len(ta))
}

func titleTokens(s string) []string {
	var out []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			out = append(out, string(cur))
			cur = cur[:0]
		}
	}
	for _, r := range strings.ToLower(s) {
		switch {
		case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul):
			flush()
			out = append(out, string(r))
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			cur = append(cur, r)
		default:
			flush()
		}
	}
	flush()
	return out
}

func segmentMatching(e *entry, title string) *html.Node {
	want := strings.ToLower(collapse(title))
	var found *html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if found != nil {
			return
		}
		if n.Type == html.ElementNode && !inlineTags[n.Data] && strings.ToLower(nodeText(n)) == want {
			found = n
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(e.node)
	for found != nil {
		var inner *html.Node
		for c := found.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && strings.ToLower(nodeText(c)) == want {
				inner = c
			}
		}
		if inner == nil {
			break
		}
		found = inner
	}
	return found
}
