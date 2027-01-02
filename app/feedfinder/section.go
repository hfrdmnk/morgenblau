package feedfinder

import (
	"context"
	"io"
	"net/url"
	"path"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"app/postkey"
	"app/sitesection"
)

const maxSectionPages = 2

func (f *Finder) feedsBeyond(ctx context.Context, doc *goquery.Document, base *url.URL, guessed []Candidate, probed map[string]*probedFeed) []Candidate {
	ctx, cancel := context.WithTimeout(ctx, probeBudget)
	defer cancel()
	if sitesection.Home(base) {
		return f.sectionFeeds(ctx, doc, base, probed, func(found []Candidate) []Candidate { return found })
	}
	for _, above := range sitesection.Above(base) {
		adoc, abase := f.fetchSection(ctx, above)
		if adoc == nil || !sitesection.SameSite(abase, base) || postkey.FromURL(abase) == postkey.FromURL(base) {
			continue
		}
		found, sure := f.pageFeeds(ctx, adoc, abase, true, probed)
		if sitesection.Home(abase) {
			holdingThePost := func(found []Candidate) []Candidate { return f.holding(ctx, found, doc, base, probed) }
			if found = holdingThePost(found); len(found) == 0 {
				found = f.sectionFeeds(ctx, adoc, abase, probed, holdingThePost)
			}
			if len(found) > 0 {
				return found
			}
			break
		}
		if sure || len(f.holding(ctx, found, doc, base, probed)) > 0 {
			return found
		}
		if anotherStream := len(found) == 0 || sitesection.Name(path.Base(abase.Path)); anotherStream {
			guessed = nil
		}
	}
	return guessed
}

func (f *Finder) sectionFeeds(ctx context.Context, doc *goquery.Document, base *url.URL, probed map[string]*probedFeed, keep func([]Candidate) []Candidate) []Candidate {
	sections := sitesection.Linked(doc, base)
	sections = sections[:min(len(sections), maxSectionPages)]
	if len(sections) == 0 {
		sections = sitesection.Guesses(base)
	}
	for _, section := range sections {
		sdoc, sbase := f.fetchSection(ctx, section)
		if sdoc == nil {
			continue
		}
		found, _ := f.pageFeeds(ctx, sdoc, sbase, true, probed)
		if found = keep(found); len(found) == 0 {
			continue
		}
		for i := range found {
			found[i].SiteURL = base.String()
		}
		return found
	}
	return nil
}

func (f *Finder) holding(ctx context.Context, found []Candidate, post *goquery.Document, postURL *url.URL, probed map[string]*probedFeed) []Candidate {
	var kept []Candidate
	for _, c := range found {
		for _, feed := range f.probeAll(ctx, []probe{{url: c.FeedURL}}, "", probed) {
			if feed.holds(post, postURL) {
				kept = append(kept, c)
			}
		}
	}
	return kept
}

func (p *probedFeed) holds(post *goquery.Document, postURL *url.URL) bool {
	key := linkKey(postURL)
	if _, listed := p.itemKeys[key]; listed {
		return true
	}
	postsSitAtTheRoot := !strings.Contains(directory(key), "/")
	linksAPost := overlapWith(listingLinkKeys(post, postURL))(p) > 0
	listsSomethingElse := !linksAPost && !markedAsPost(post) && contentLinks(post, postURL, p.itemHosts) >= minListingPosts
	return p.beside(key) && !(postsSitAtTheRoot && listsSomethingElse)
}

func (p *probedFeed) beside(key string) bool {
	for item := range p.itemKeys {
		if directory(item) == directory(key) {
			return true
		}
	}
	return false
}

func markedAsPost(page *goquery.Document) bool {
	return page.Find("article").Length() == 1 || page.Find(`meta[property="og:type"][content="article"]`).Length() > 0
}

func directory(key string) string {
	key, _, _ = strings.Cut(key, "?")
	segments := strings.Split(key, "/")
	segments = segments[:len(segments)-1]
	for i, s := range segments {
		if strings.Trim(s, "0123456789") == "" {
			segments[i] = "#"
		}
	}
	return strings.Join(segments, "/")
}

func (f *Finder) fetchSection(ctx context.Context, section *url.URL) (*goquery.Document, *url.URL) {
	req, err := newGET(ctx, section.String())
	if err != nil {
		return nil, nil
	}
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, nil
	}
	defer resp.Body.Close()
	if _, isFeed := feedContentTypes[strings.ToLower(mediaType(resp))]; isFeed || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil
	}
	doc, err := goquery.NewDocumentFromReader(io.LimitReader(resp.Body, maxFeedSniffBytes))
	if err != nil {
		return nil, nil
	}
	return doc, finalURL(resp, req.URL)
}
