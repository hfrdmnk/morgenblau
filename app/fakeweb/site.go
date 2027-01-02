package fakeweb

import (
	"fmt"
	"slices"
	"strings"

	"pgregory.net/rapid"
)

const (
	domain      = "news.example.com"
	otherDomain = "words.example.org"
)

type Place string

const (
	AtRoot      Place = "root"
	InSection   Place = "section"
	OnSubdomain Place = "subdomain"
	Elsewhere   Place = "another domain"
)

type Advert string

const (
	Everywhere  Advert = "every page"
	ListingOnly Advert = "listing"
	AsAnchor    Advert = "anchor on the listing"
	Nowhere     Advert = "nowhere"
)

type Feed struct {
	Path        string
	Format      string
	ContentType string
	Advert      Advert
	Newest      int
	Dated       bool
	Topic       bool
	Links       bool
	Podcast     bool
	Tracked     bool
	SiteWide    bool
}

type SecondBlog struct {
	Path    string
	HasFeed bool
}

type Site struct {
	Place      Place
	Section    string
	Label      string
	Linked     bool
	Teaser     bool
	WWW        bool
	Slash      bool
	PostPath   string
	PostCount  int
	Related    int
	Marked     bool
	Layout     string
	Dated      bool
	Popular    bool
	Tags       bool
	NavLinks   int
	Comments   bool
	MainLast   bool
	PageData   bool
	Scripted   bool
	Feed       *Feed
	SecondBlog *SecondBlog
}

func (s Site) GoString() string {
	type plain Site
	out := fmt.Sprintf("%+v", plain(s))
	if s.Feed != nil {
		out += fmt.Sprintf(" feed %+v", *s.Feed)
	}
	if s.SecondBlog != nil {
		out += fmt.Sprintf(" second blog %+v", *s.SecondBlog)
	}
	return out
}

var (
	guessableSections = []string{"/blog", "/writing"}
	namedSections     = append(slices.Clone(guessableSections), "/journal", "/articles")
	labelledSections  = append(slices.Clone(namedSections), "/stories")
	guessableFeeds    = []string{"/feed.xml", "/rss.xml", "/atom.xml", "/index.xml", "/feed", "/rss"}
	contentTypes      = map[string]string{"rss": "application/rss+xml", "atom": "application/atom+xml", "json": "application/feed+json"}
)

func SiteWithFeed() *rapid.Generator[Site] {
	return rapid.Custom(func(t *rapid.T) Site {
		s := blog(t)
		f := Feed{
			Format:  rapid.SampledFrom([]string{"rss", "atom", "json"}).Draw(t, "format"),
			Advert:  rapid.SampledFrom([]Advert{Everywhere, ListingOnly, AsAnchor, Nowhere}).Draw(t, "advert"),
			Newest:  rapid.IntRange(3, s.PostCount).Draw(t, "newest posts in the feed"),
			Topic:   rapid.Bool().Draw(t, "topic feed"),
			Links:   rapid.Bool().Draw(t, "feed of links to other sites"),
			Tracked: rapid.Bool().Draw(t, "feed links carry tracking"),
		}
		s.Scripted = rapid.Bool().Draw(t, "a script draws the post list")
		f.Podcast = !s.Scripted && rapid.Bool().Draw(t, "podcast feed")
		f.Dated = f.Topic || f.Links || rapid.Bool().Draw(t, "feed shows dates")
		paths := guessableFeeds
		if f.Advert != Nowhere {
			paths = append(slices.Clone(paths), "/subscribe/posts.xml", "/feed.json")
		}
		f.Path = rapid.SampledFrom(paths).Draw(t, "feed path")
		if rapid.Bool().Draw(t, "feed beside the listing") {
			f.Path = s.Section + f.Path
			f.SiteWide = s.Place == InSection && f.Advert != Nowhere && rapid.Bool().Draw(t, "the whole site has a feed too")
		}
		f.ContentType = rapid.SampledFrom([]string{contentTypes[f.Format], "text/plain", "text/html"}).Draw(t, "content type")
		s.Feed = &f
		return s
	})
}

func SiteWithoutFeed() *rapid.Generator[Site] { return rapid.Custom(blog) }

func SiteOnOneDomain() *rapid.Generator[Site] {
	return SiteWithoutFeed().Filter(func(s Site) bool { return s.Place != Elsewhere })
}

func WithSecondBlog(sites *rapid.Generator[Site]) *rapid.Generator[Site] {
	return rapid.Custom(func(t *rapid.T) Site {
		s := sites.Draw(t, "site")
		s.SecondBlog = &SecondBlog{
			Path:    rapid.SampledFrom([]string{"/notes", "/letters"}).Draw(t, "second blog"),
			HasFeed: s.Feed != nil && rapid.Bool().Draw(t, "second blog has a feed"),
		}
		return s
	})
}

func blog(t *rapid.T) Site {
	s := Site{
		Place:     rapid.SampledFrom([]Place{AtRoot, InSection, OnSubdomain, Elsewhere}).Draw(t, "place"),
		Linked:    rapid.Bool().Draw(t, "linked from the homepage"),
		Teaser:    rapid.Bool().Draw(t, "homepage teases posts"),
		WWW:       rapid.Bool().Draw(t, "canonical host is www"),
		Slash:     rapid.Bool().Draw(t, "listing ends in a slash"),
		PostCount: rapid.IntRange(5, 14).Draw(t, "posts"),
		Related:   rapid.IntRange(0, 3).Draw(t, "related links on a post"),
		Marked:    rapid.Bool().Draw(t, "posts are marked as articles"),
		Layout:    rapid.SampledFrom([]string{"list", "cards", "rows", "plain"}).Draw(t, "layout"),
		Dated:     rapid.Bool().Draw(t, "listing shows dates"),
		Popular:   rapid.Bool().Draw(t, "popular sidebar"),
		Tags:      rapid.Bool().Draw(t, "tag links"),
		NavLinks:  rapid.IntRange(0, 6).Draw(t, "menu links"),
		Comments:  rapid.Bool().Draw(t, "comments feeds"),
		MainLast:  rapid.Bool().Draw(t, "other feeds come first"),
		PageData:  rapid.Bool().Draw(t, "pages advertise their data as JSON"),
	}
	postPaths := []string{"/posts/", "/", "/2026/03/"}
	switch s.Place {
	case InSection:
		s.Section = rapid.SampledFrom(labelledSections).Draw(t, "section")
		s.Label = "Blog"
		if slices.Contains(namedSections, s.Section) {
			s.Label = rapid.SampledFrom([]string{"Blog", "Things I wrote"}).Draw(t, "label")
		}
		postPaths = append([]string{s.Section + "/", s.Section + "/2026/03/"}, postPaths...)
	case OnSubdomain:
		s.Label = rapid.SampledFrom([]string{"Blog", "Things I wrote"}).Draw(t, "label")
	case Elsewhere:
		s.Label = rapid.SampledFrom([]string{"Blog", "Writing"}).Draw(t, "label")
	}
	s.PostPath = rapid.SampledFrom(postPaths).Draw(t, "post path")
	return s
}

func (s Site) home() string {
	if s.WWW {
		return "https://www." + domain
	}
	return "https://" + domain
}

func (s Site) blogOrigin() string {
	switch s.Place {
	case OnSubdomain:
		return "https://blog." + domain
	case Elsewhere:
		return "https://" + otherDomain
	}
	return s.home()
}

func (s Site) ListingURL() string {
	if s.Slash || s.Section == "" {
		return s.blogOrigin() + s.Section + "/"
	}
	return s.blogOrigin() + s.Section
}

func (s Site) FeedURL() string { return s.blogOrigin() + s.Feed.Path }

func (s Site) PostURL(i int) string { return s.blogOrigin() + s.PostPath + slug(i) }

func (s Site) siteWideFeedURL() string { return s.home() + "/feed" }

func (s Site) SecondListingURL() string { return s.home() + s.SecondBlog.Path }

func (s Site) SecondFeedURL() string { return s.SecondListingURL() + "/feed.xml" }

func (s Site) SecondBlogInputs() []string {
	return []string{s.SecondListingURL(), s.SecondListingURL() + "/", s.SecondListingURL() + "/note-1"}
}

func (s Site) HomepageLeadsToTheBlog() bool {
	switch {
	case s.Place == AtRoot || s.Linked:
		return true
	case s.SecondBlog != nil:
		return false
	case s.Place == InSection:
		return slices.Contains(guessableSections, s.Section)
	}
	return s.Place == OnSubdomain
}

func (s Site) postsLeadToTheBlog() bool {
	return s.Place != InSection || strings.HasPrefix(s.PostPath, s.Section+"/") || s.HomepageLeadsToTheBlog()
}

func (s Site) homepageTellsPostsFromEpisodes() bool {
	return s.Feed == nil || !s.Feed.Podcast || s.Teaser || s.Place == AtRoot
}

func (s Site) PageInputs() []string {
	in := variants(s.ListingURL())
	if s.Feed != nil && s.Feed.SiteWide {
		return in
	}
	if s.postsLeadToTheBlog() {
		in = append(in, variants(s.PostURL(1))...)
		if s.Marked || s.PostPath != "/" {
			in = append(in, variants(s.PostURL(s.PostCount/2+1))...)
		}
		in = append(in, variants(s.PostURL(s.PostCount))...)
	}
	if s.HomepageLeadsToTheBlog() && s.homepageTellsPostsFromEpisodes() {
		in = append(in, variants(s.home()+"/")...)
	}
	slices.Sort(in)
	return slices.Compact(in)
}

func (s Site) FeedInputs() []string {
	feed := s.FeedURL()
	return []string{feed, overHTTP(feed), otherWWW(feed), tracked(feed)}
}

func variants(raw string) []string {
	flipped := raw + "/"
	if bare, ok := strings.CutSuffix(raw, "/"); ok {
		flipped = bare
	}
	return []string{raw, flipped, overHTTP(raw), otherWWW(raw), tracked(raw), overHTTP(otherWWW(tracked(raw)))}
}

func overHTTP(raw string) string { return strings.Replace(raw, "https://", "http://", 1) }

func otherWWW(raw string) string {
	if strings.Contains(raw, "://www.") {
		return strings.Replace(raw, "://www.", "://", 1)
	}
	return strings.Replace(raw, "://", "://www.", 1)
}

func tracked(raw string) string { return raw + "?utm_source=newsletter&fbclid=abc" }
