package webfeed

import (
	"context"
	"net/url"
	"slices"
	"strings"

	"app/postkey"
	"app/sitesection"
)

const (
	sectionMinItems = 5
	maxSectionPages = 2
)

func (s *session) preferSection(ctx context.Context, home *Result) (*Result, error) {
	if home.listing == nil {
		return home, nil
	}
	posts := outsideMenus(home)
	weak := !home.Healthy() || len(posts) < sectionMinItems
	var targets []string
	if linked := sectionCandidate(home.listing, posts, weak); linked != "" {
		targets = []string{linked}
	} else if weak && isFrontPage(home.listing.url) && len(sitesection.Linked(home.listing.doc, home.listing.base)) == 0 {
		for _, guess := range sitesection.Guesses(home.listing.url) {
			targets = append(targets, guess.String())
		}
	}
	for _, target := range targets {
		sec, err := s.setup(ctx, target, "", nil)
		if ctx.Err() != nil {
			return home, ctx.Err()
		}
		if err == nil && sectionBetter(home, sec) {
			return movedTo(sec, home), nil
		}
	}
	return home, nil
}

func movedTo(sec, home *Result) *Result {
	rec := &sec.Recipe.Setup
	rec.Stages = append(append(slices.Clone(home.Recipe.Setup.Stages), "section"), rec.Stages...)
	rec.Section = &SectionRecord{From: home.Recipe.ListingURL, Judge: home.Recipe.Setup.Judge}
	if home.Title != "" {
		sec.Title = home.Title
	}
	return sec
}

func isFrontPage(u *url.URL) bool {
	listing := strings.Trim(u.Path, "/")
	return listing == "" || defaultDocuments[listing]
}

func (s *session) listingOf(ctx context.Context, rawPost string) (*Result, error) {
	post, err := url.Parse(strings.TrimSpace(rawPost))
	if err != nil || isFrontPage(post) {
		return nil, nil
	}
	for _, above := range sitesection.Above(post) {
		page := s.readable(ctx, above)
		if page == nil {
			continue
		}
		pages := []*pageDoc{page}
		if isFrontPage(page.url) {
			for _, section := range s.sectionsOf(page) {
				if p := s.readable(ctx, section); p != nil {
					pages = append(pages, p)
				}
			}
		}
		for _, p := range pages {
			if !p.links(post.String()) {
				continue
			}
			res, err := s.setup(ctx, p.url.String(), "", nil)
			if err == nil {
				res, err = s.preferSection(ctx, res)
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if err == nil && res.Healthy() && s.listsThePost(ctx, res, post) {
				res.Recipe.Setup.Stages = append([]string{"above"}, res.Recipe.Setup.Stages...)
				if res.Recipe.Setup.Section == nil {
					res.Recipe.Setup.Section = &SectionRecord{From: rawPost}
				}
				return res, nil
			}
		}
	}
	return nil, ctx.Err()
}

func (s *session) sectionsOf(home *pageDoc) []*url.URL {
	linked := sitesection.Linked(home.doc, home.base)
	if len(linked) == 0 {
		return sitesection.Guesses(home.url)
	}
	own := slices.DeleteFunc(linked, func(u *url.URL) bool { return !onSite(u, home.url) })
	return own[:min(len(own), maxSectionPages)]
}

func onSite(u, home *url.URL) bool {
	return sitesection.SameSite(u, home) || sitesection.Within(u, home)
}

func (s *session) readable(ctx context.Context, u *url.URL) *pageDoc {
	if !s.robotsFor(ctx, u.Scheme+"://"+u.Host).allowed(u.RequestURI()) {
		return nil
	}
	p, err := listingPage(s.get(ctx, u.String()))
	if err != nil {
		return nil
	}
	return p
}

func (s *session) listsThePost(ctx context.Context, listing *Result, post *url.URL) bool {
	key := postkey.FromURL(post)
	posts := outsideMenus(listing)
	i := slices.IndexFunc(posts, func(it Item) bool { return postkey.URL(it.URL) == key })
	if i < 0 {
		return false
	}
	pasted := s.fetchArticles(ctx, []string{posts[i].URL})[posts[i].URL]
	return pasted.otherPosts < sectionMinItems
}

func outsideMenus(r *Result) []Item {
	if r.listing == nil {
		return r.Items
	}
	outside := map[string]bool{}
	for _, a := range r.listing.anchors {
		if inMenu, _ := navContext(a.node); !inMenu {
			outside[a.key] = true
		}
	}
	return slices.DeleteFunc(slices.Clone(r.Items), func(it Item) bool { return !outside[postkey.URL(it.URL)] })
}

func sectionBetter(home, sec *Result) bool {
	if sec.listing == nil || !sec.Healthy() {
		return false
	}
	posts, secPosts := outsideMenus(home), outsideMenus(sec)
	if !home.Healthy() || len(posts) == 0 {
		return len(secPosts) > len(posts)
	}
	have := map[string]bool{}
	for _, it := range secPosts {
		have[postkey.URL(it.URL)] = true
	}
	return !slices.ContainsFunc(posts, func(it Item) bool { return !have[postkey.URL(it.URL)] })
}

func sectionCandidate(p *pageDoc, items []Item, weak bool) string {
	listing := strings.Trim(p.url.Path, "/")
	if readerChoseADeeperPage := strings.Contains(listing, "/"); readerChoseADeeperPage {
		return ""
	}
	links := map[string]string{}
	for _, a := range p.anchors {
		u, err := url.Parse(a.url)
		if err != nil || !sitesection.SameSite(u, p.url) {
			continue
		}
		seg := strings.Trim(u.Path, "/")
		if seg == "" || strings.Contains(seg, "/") || seg == listing {
			continue
		}
		if _, ok := links[seg]; !ok {
			u.RawQuery = ""
			links[seg] = u.String()
		}
	}
	if seg := teaserSection(p.url, items); seg != "" && links[seg] != "" {
		return links[seg]
	}
	if weak && isFrontPage(p.url) {
		for _, section := range sitesection.Linked(p.doc, p.base) {
			if onSite(section, p.url) {
				return section.String()
			}
		}
	}
	return ""
}

func teaserSection(listing *url.URL, items []Item) string {
	section := ""
	for _, it := range items {
		u, err := url.Parse(it.URL)
		if err != nil || !sitesection.SameSite(u, listing) {
			continue
		}
		first, rest, _ := strings.Cut(strings.Trim(u.Path, "/"), "/")
		isYearArchive := strings.Trim(first, "0123456789") == ""
		if rest == "" || isYearArchive || (section != "" && first != section) {
			return ""
		}
		section = first
	}
	return section
}
