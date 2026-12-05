package webfeed

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/cache"

	"app/postkey"
)

type PollInput struct {
	Recipe        Recipe
	ETag          string
	LastModified  string
	LinkSetHash   string
	History       []GoodPoll
	Known         []Item
	Unconditional bool
}

type PollResult struct {
	Verdict      PollVerdict
	Reason       Reason
	Blocked      bool
	NotModified  bool
	Items        []Item
	Excerpts     map[string]string
	ETag         string
	LastModified string
	LinkSetHash  string
	URLTemplate  string

	page *fetchedPage
}

type fetchedPage struct {
	body []byte
	doc  *pageDoc
}

func Poll(ctx context.Context, in PollInput, opts Options) (*PollResult, error) {
	if opts.Client == nil {
		return nil, errClient
	}
	r := in.Recipe
	target, wantHTML := r.ListingURL, true
	switch r.Mode {
	case ModeSitemap:
		target, wantHTML = r.FeedURL, false
	case ModeStreams, ModeCSS:
	default:
		return nil, fmt.Errorf("%w: %s", errUnsupportedMode, r.Mode)
	}
	s := newSession(opts)
	if !s.robotsAllow(ctx, target, opts.CacheRobots) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return broken(&PollResult{}, ReasonRobots, true), nil
	}
	resp := s.pollFetch(ctx, target, r.Lang, in)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := &PollResult{ETag: resp.header.Get("ETag"), LastModified: resp.header.Get("Last-Modified")}
	if resp.err == nil && resp.status == http.StatusNotModified {
		out.Verdict, out.NotModified = PollOK, true
		out.ETag, out.LastModified, out.LinkSetHash = in.ETag, in.LastModified, in.LinkSetHash
		return out, nil
	}
	if reason, blocked := responseTier0(resp, wantHTML); reason != "" {
		return broken(out, reason, blocked), nil
	}

	var p *pageDoc
	var items []Item
	body := resp.body
	if r.Mode == ModeSitemap {
		root := resp
		match := sitemapMatch(r)
		tree := walkSitemaps([]string{target}, r.ListingURL, func(rawURL string) *response {
			if got := root; got != nil {
				root = nil
				return got
			}
			return s.fetchOnce(ctx, rawURL, maxBody)
		}, func(su sitemapURL) bool { return match(su.loc) })
		if tree.rootErr != nil {
			return broken(out, ReasonNotHTML, false), nil
		}
		if tree.rootIndex {
			out.ETag, out.LastModified = "", ""
		}
		if tree.source != nil {
			body = tree.source
		}
		items = sitemapItems(tree.found, match)
		out.LinkSetHash = hashKeys(itemURLKeys(items))
	} else {
		var err error
		if p, err = parsePage(resp.body, resp.url); err != nil {
			return broken(out, ReasonNotHTML, false), nil
		}
		if reason := pageTier0(p); reason != "" {
			return broken(out, reason, false), nil
		}
		out.LinkSetHash = linkSetHash(p)
	}
	if !in.Unconditional && in.LinkSetHash != "" && out.LinkSetHash == in.LinkSetHash {
		out.Verdict, out.NotModified = PollOK, true
		return out, nil
	}

	if p != nil {
		var err error
		if items, err = applyPage(r, p); err != nil {
			return nil, err
		}
		if len(items) == 0 {
			if reason := emptyTier0(p, resp.body); reason != "" {
				return broken(out, reason, false), nil
			}
		}
	}
	templates := streamTemplates(r.Streams)
	out.Items = items
	out.URLTemplate = DominantTemplate(items, templates)
	out.page = &fetchedPage{body: body, doc: p}
	if reason := drift(items, out.URLTemplate, in.History); reason != "" {
		out.Verdict, out.Reason = PollSuspect, reason
		return out, nil
	}
	s.datePosts(ctx, r, items, in.Known)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sortItems(items, r.Order)
	out.Verdict = PollOK
	if p != nil {
		out.Excerpts = listingExcerpts(p, items)
	}
	return out, nil
}

func (s *session) datePosts(ctx context.Context, r Recipe, items, known []Item) {
	stored := make(map[string]time.Time, len(known))
	for _, k := range known {
		stored[postkey.URL(k.URL)] = k.Date
	}
	var fetch []string
	for i := range items {
		if !items[i].Date.IsZero() {
			continue
		}
		if d, ok := stored[postkey.URL(items[i].URL)]; ok {
			items[i].Date = d
			continue
		}
		if r.DateSource == DateSourceArticle && len(fetch) < calibrateItems {
			fetch = append(fetch, items[i].URL)
		}
	}
	if len(fetch) == 0 {
		return
	}
	s.setLang(r.Lang)
	infos := s.fetchArticles(ctx, fetch)
	if !trustArticleDates(infos) {
		return
	}
	for i := range items {
		if info := infos[items[i].URL]; info != nil && items[i].Date.IsZero() {
			items[i].Date = info.published
		}
	}
}

func (r *PollResult) Page() []byte {
	if r.page == nil {
		return nil
	}
	return r.page.body
}

func broken(out *PollResult, reason Reason, blocked bool) *PollResult {
	out.Verdict, out.Reason, out.Blocked = PollBroken, reason, blocked
	return out
}

func (s *session) pollFetch(ctx context.Context, rawURL, lang string, in PollInput) *response {
	h := http.Header{}
	if !in.Unconditional {
		if in.ETag != "" {
			h.Set("If-None-Match", in.ETag)
		}
		if in.LastModified != "" {
			h.Set("If-Modified-Since", in.LastModified)
		}
	}
	return s.fetch(ctx, rawURL, lang, maxBody, h)
}

func linkSetHash(p *pageDoc) string {
	keys := make([]string, 0, len(p.anchors))
	for _, a := range p.anchors {
		keys = append(keys, a.key)
	}
	return hashKeys(keys)
}

func itemURLKeys(items []Item) []string {
	urls := make([]string, len(items))
	for i, it := range items {
		urls[i] = it.URL
	}
	return urlKeys(urls)
}

func hashKeys(keys []string) string {
	sum := sha256.Sum256([]byte(strings.Join(keySet(keys), "\n")))
	return hex.EncodeToString(sum[:16])
}

func (s *session) robotsAllow(ctx context.Context, rawURL string, cached bool) bool {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return true
	}
	origin := u.Scheme + "://" + u.Host
	if cached {
		return s.cachedRobots(ctx, origin).allowed(u.RequestURI())
	}
	return s.robotsFor(ctx, origin).allowed(u.RequestURI())
}

const robotsTTL = 24 * time.Hour

func (s *session) cachedRobots(ctx context.Context, origin string) robots {
	rb, err := cache.Remember(ctx, "webfeed:robots:"+origin, robotsTTL, func(ctx context.Context) (robots, error) {
		return s.robotsFor(ctx, origin), ctx.Err()
	})
	if err != nil {
		return s.robotsFor(ctx, origin)
	}
	return rb
}
