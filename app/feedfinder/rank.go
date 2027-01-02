package feedfinder

import (
	"cmp"
	"context"
	"net/url"
	"regexp"
	"slices"
	"time"

	"github.com/PuerkitoBio/goquery"

	"app/postkey"
	"app/safehttp"
	"app/sitesection"
)

const (
	plainJSON  = "application/json"
	rankBudget = 3 * time.Second
)

var (
	commentAnchor = regexp.MustCompile(`^c(?:omment-)?\d+$`)
	commentWord   = regexp.MustCompile(`(?i)[ck]om+ent`)
)

func (f *Finder) advertisedFeeds(ctx context.Context, doc *goquery.Document, base *url.URL, probed map[string]*probedFeed) []Candidate {
	advertised := extractLinkRels(doc, base)
	doubtful := func(c Candidate) bool {
		return c.ContentType == plainJSON || commentWord.MatchString(c.Title+" "+c.FeedURL)
	}
	if len(advertised) < 2 && !slices.ContainsFunc(advertised, doubtful) {
		return advertised
	}
	ctx, cancel := context.WithTimeout(ctx, rankBudget)
	defer cancel()

	var probes []probe
	for _, c := range advertised[:min(len(advertised), maxHintProbes)] {
		probes = append(probes, probe{url: c.FeedURL})
	}
	feeds := f.probeAll(ctx, probes, safehttp.LanguageTag(doc.Find("html").First().AttrOr("lang", "")), probed)
	read := func(c Candidate) *probedFeed {
		if p := probed[c.FeedURL]; p != nil {
			return p
		}
		return &probedFeed{}
	}
	advertised = slices.DeleteFunc(advertised, func(c Candidate) bool { return c.ContentType == plainJSON && read(c).notAFeed })
	if !slices.ContainsFunc(advertised, func(c Candidate) bool { return !read(c).comments }) {
		return nil
	}
	fitsBetter := byFit(doc, base, feeds)
	allAnswered := !slices.ContainsFunc(probes, func(p probe) bool { return probed[p.url] == nil })
	slices.SortStableFunc(advertised, func(a, b Candidate) int {
		if order := fitsBetter(read(a), read(b)); order != 0 || !allAnswered {
			return order
		}
		return byNewest(read(a), read(b))
	})
	return advertised
}

func byFit(doc *goquery.Document, base *url.URL, feeds []*probedFeed) func(a, b *probedFeed) int {
	overlap := overlapWith(listingLinkKeys(doc, base))
	pageIsAPost := !sitesection.Home(base) && slices.ContainsFunc(feeds, func(p *probedFeed) bool { return p.holds(doc, base) })
	fit := func(p *probedFeed) int {
		switch {
		case p.comments:
			return -1
		case !pageIsAPost:
			return overlap(p)
		case p.beside(postkey.FromURL(base)):
			return 1
		}
		return 0
	}
	return func(a, b *probedFeed) int { return cmp.Compare(fit(b), fit(a)) }
}

func byNewest(a, b *probedFeed) int {
	return slices.CompareFunc(b.newestFirst, a.newestFirst, time.Time.Compare)
}

func overlapWith(links map[string]struct{}) func(*probedFeed) int {
	return func(p *probedFeed) int {
		n := 0
		for k := range p.itemKeys {
			if _, ok := links[k]; ok {
				n++
			}
		}
		return n
	}
}
