package fakeweb

import (
	"encoding/json/v2"
	"fmt"
	"strings"
)

const htmlType = "text/html; charset=utf-8"

var topics = []string{
	"the reading queue", "calm notifications", "slow software", "our server costs", "a year of digests", "long reading sessions",
	"the archive search", "small teams", "better feeds", "offline mode", "winter gardens", "old maps", "border towns", "kitchen radios",
}

func slug(i int) string { return fmt.Sprintf("%s-%d", strings.ReplaceAll(topics[i-1], " ", "-"), i) }

func title(i int) string { return fmt.Sprintf("What we learned about %s", topics[i-1]) }

func postDay(i int) string { return fmt.Sprintf("2026-03-%02d", 28-i) }

func (s Site) pages() web {
	w := web{}
	html := func(rawURL, head, main string) {
		if s.PageData {
			w.put(s.home()+"/api/page", "application/json", `{"id":1,"title":"Example Publication"}`)
			head = `<link rel="alternate" type="application/json" title="JSON" href="` + s.home() + `/api/page">` + head
		}
		w.put(rawURL, htmlType, `<!doctype html><html lang="en"><head><title>Example Publication</title>`+head+`</head><body>`+s.menu()+`<main>`+main+`</main>`+
			`<footer><a href="/imprint">Imprint</a> <a href="https://social.example/@writer">Social</a></footer></body></html>`)
	}
	s.serveFeeds(w)
	advertised := Everywhere
	if s.Feed != nil {
		advertised = s.Feed.Advert
	}
	everywhere, onListing, anchor := "", "", ""
	switch advertised {
	case Everywhere:
		everywhere, onListing = s.adverts(s.feeds()), s.adverts(s.feeds())
	case ListingOnly:
		onListing = s.adverts(s.feeds())
	case AsAnchor:
		for _, f := range s.feeds() {
			anchor += `<p><a href="` + f.url + `">` + f.name + ` RSS</a></p>`
		}
	}

	teaser := `<h1>Hello</h1><p>I write software and letters.</p>`
	if s.Teaser {
		teaser += s.list(3)
	}
	html(s.home()+"/", everywhere, teaser)
	html(s.home()+"/about", everywhere, `<h1>About</h1><p>Written by one person.</p>`)
	html(s.ListingURL(), onListing, `<h1>Everything</h1>`+anchor+s.list(s.PostCount)+s.popular())
	for i := 1; i <= s.PostCount; i++ {
		head := everywhere
		if s.Comments && advertised == Everywhere {
			own := s.commentsOn(i)
			head = s.adverts(s.inOrder(s.feeds(), own))
			w.put(own.url, contentTypes[s.format()], feedBody(s.format(), own.name, own.entries))
		}
		html(s.PostURL(i), head, s.post(i)+s.related(i))
	}
	if s.SecondBlog != nil {
		s.serveSecondBlog(w, html)
	}
	return w
}

func (s Site) menu() string {
	links := `<a href="` + s.home() + `/">Home</a><a href="` + s.home() + `/about">About</a>`
	for i := range s.NavLinks {
		links += fmt.Sprintf(`<a href="%s/page-%d">Page %d</a>`, s.home(), i, i)
	}
	if s.Linked && s.Place != AtRoot {
		links += `<a href="` + s.ListingURL() + `">` + s.Label + `</a>`
	}
	if s.Linked && s.SecondBlog != nil {
		links += `<a href="` + s.SecondListingURL() + `">Notes</a>`
	}
	return `<header><nav>` + links + `</nav></header>`
}

func (s Site) list(n int) string {
	if s.Scripted {
		return `<div id="entries"></div><script src="/entries.js"></script>`
	}
	var b strings.Builder
	b.WriteString(`<div class="entries">`)
	for i := 1; i <= n; i++ {
		date, tag := "", ""
		if s.Dated {
			date = `<time datetime="` + postDay(i) + `">` + postDay(i) + `</time>`
		}
		if s.Tags {
			tag = fmt.Sprintf(`<a class="tag" href="%s/tags/topic-%d">topic %d</a>`, s.blogOrigin(), i%3, i%3)
		}
		link := `<a href="` + s.PostURL(i) + `">` + title(i) + `</a>`
		switch s.Layout {
		case "list":
			b.WriteString(`<li><h2>` + link + `</h2>` + date + tag + `<p>A short excerpt.</p></li>`)
		case "cards":
			b.WriteString(`<article class="card">` + tag + `<h3>` + link + `</h3><p>A short excerpt.</p>` + date + `<a href="` + s.PostURL(i) + `">Read more</a></article>`)
		case "rows":
			b.WriteString(`<div class="row"><div>` + date + `</div><div>` + link + `</div><div>` + tag + `</div></div>`)
		default:
			b.WriteString(`<p>` + date + ` ` + link + ` ` + tag + `</p>`)
		}
	}
	return b.String() + `</div>`
}

func (s Site) popular() string {
	if !s.Popular || s.Scripted {
		return ""
	}
	out := `<aside><h2>Popular</h2><ul>`
	for i := s.PostCount - 2; i <= s.PostCount; i++ {
		out += `<li><a href="` + s.PostURL(i) + `">` + title(i) + `</a></li>`
	}
	return out + `</ul></aside>`
}

func (s Site) post(i int) string {
	body := `<h1>` + title(i) + `</h1><p>The text of the post.</p>`
	if s.Marked {
		return `<article>` + body + `</article>`
	}
	return body
}

func (s Site) related(post int) string {
	if s.Related == 0 {
		return ""
	}
	out := `<section><h2>Related</h2>`
	for n := 1; n <= s.Related; n++ {
		i := (post+n-1)%s.PostCount + 1
		out += `<p><a href="` + s.PostURL(i) + `">` + title(i) + `</a></p>`
	}
	return out + `</section>`
}

type entry struct{ link, title, day string }

type feed struct {
	name, url string
	entries   []entry
}

func (s Site) format() string {
	if s.Feed == nil {
		return "rss"
	}
	return s.Feed.Format
}

func (s Site) feeds() []feed {
	var all []feed
	if s.Feed != nil {
		all = append(all, feed{"Posts", s.FeedURL(), s.newest(func(int) bool { return true })})
		if s.Feed.Topic {
			all = append(all, feed{"Topic 1", s.blogOrigin() + "/tags/topic-1/posts.xml", s.newest(func(i int) bool { return i%3 == 1 })})
		}
		if s.Feed.Links {
			all = s.inOrder(all, feed{"Links", s.blogOrigin() + "/links/posts.xml", []entry{
				{"https://project.example.org/", "A project", "2026-02-03"}, {"https://essays.example.net/on-reading", "An essay", "2026-02-02"},
			}})
		}
		if s.Feed.Podcast {
			all = s.inOrder(all, feed{"Podcast", s.blogOrigin() + "/podcast/episodes.xml", []entry{
				{s.blogOrigin() + "/episodes/two", "Episode two", "2026-04-03"}, {s.blogOrigin() + "/episodes/one", "Episode one", "2026-04-02"},
			}})
		}
	}
	if !s.Comments {
		return all
	}
	comments := feed{name: "Comments", url: s.blogOrigin() + "/comments/posts.xml"}
	for i := 1; i <= s.PostCount; i++ {
		comments.entries = append(comments.entries, s.commentOn(i))
	}
	return s.inOrder(all, comments)
}

func (s Site) inOrder(feeds []feed, other feed) []feed {
	if s.MainLast {
		return append([]feed{other}, feeds...)
	}
	return append(feeds, other)
}

func (s Site) newest(included func(post int) bool) []entry {
	var out []entry
	for i := 1; i <= s.PostCount && len(out) < s.Feed.Newest; i++ {
		if !included(i) {
			continue
		}
		e := entry{link: s.PostURL(i), title: title(i)}
		if s.Feed.Tracked {
			e.link += "?utm_source=rss&utm_medium=feed"
		}
		if s.Feed.Dated {
			e.day = postDay(i)
		}
		out = append(out, e)
	}
	return out
}

func (s Site) commentOn(post int) entry {
	return entry{fmt.Sprintf("%s#comment-%d", s.PostURL(post), post), "A comment", "2026-04-01"}
}

func (s Site) commentsOn(post int) feed {
	return feed{"Comments on " + title(post), s.PostURL(post) + "/comments.xml", []entry{s.commentOn(post)}}
}

func (s Site) adverts(feeds []feed) string {
	out := ""
	for _, f := range feeds {
		out += `<link rel="alternate" type="` + contentTypes[s.format()] + `" title="` + f.name + `" href="` + f.url + `">`
	}
	return out
}

func (s Site) serveFeeds(w web) {
	for _, f := range s.feeds() {
		contentType, name := contentTypes[s.format()], f.name
		if s.Feed != nil && f.url == s.FeedURL() {
			contentType, name = s.Feed.ContentType, "Example Publication"
		}
		w.put(f.url, contentType, feedBody(s.format(), name, f.entries))
	}
	if s.Feed != nil && s.Feed.SiteWide {
		everything := s.newest(func(post int) bool { return post <= 3 })
		for i := range 4 {
			everything = append(everything, entry{fmt.Sprintf("%s/company/update-%d", s.home(), i), "Company news", "2026-04-05"})
		}
		w.put(s.siteWideFeedURL(), contentTypes[s.format()], feedBody(s.format(), "Everything", everything))
	}
}

func (s Site) serveSecondBlog(w web, html func(rawURL, head, main string)) {
	head, list := "", `<h1>Notes</h1>`
	notes := make([]entry, 4)
	for i := range notes {
		note := entry{link: fmt.Sprintf("%s/note-%d", s.SecondListingURL(), i+1), title: fmt.Sprintf("A short note about item %d", i+1)}
		notes[i] = note
		list += `<p><a href="` + note.link + `">` + note.title + `</a></p>`
		html(note.link, "", `<article><h1>`+note.title+`</h1><p>The note.</p></article>`)
	}
	if s.SecondBlog.HasFeed {
		head = `<link rel="alternate" type="application/rss+xml" title="Notes" href="` + s.SecondFeedURL() + `">`
		w.put(s.SecondFeedURL(), contentTypes["rss"], feedBody("rss", "Example Notes", notes))
	}
	html(s.SecondListingURL(), head, list)
}

func feedBody(format, name string, entries []entry) string {
	var b strings.Builder
	switch format {
	case "atom":
		b.WriteString(`<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom"><title>` + name + `</title>`)
		for _, e := range entries {
			date := ""
			if e.day != "" {
				date = `<published>` + e.day + `T09:00:00Z</published>`
			}
			b.WriteString(`<entry><title>` + e.title + `</title><link href="` + strings.ReplaceAll(e.link, "&", "&amp;") + `"/><id>` + strings.ReplaceAll(e.link, "&", "&amp;") + `</id>` + date + `</entry>`)
		}
		b.WriteString(`</feed>`)
	case "json":
		type item struct {
			ID    string `json:"id"`
			URL   string `json:"url"`
			Title string `json:"title"`
			Date  string `json:"date_published,omitempty"`
		}
		items := make([]item, len(entries))
		for i, e := range entries {
			items[i] = item{ID: e.link, URL: e.link, Title: e.title}
			if e.day != "" {
				items[i].Date = e.day + "T09:00:00Z"
			}
		}
		out, err := json.Marshal(map[string]any{"version": "https://jsonfeed.org/version/1.1", "title": name, "items": items})
		if err != nil {
			panic(err)
		}
		return string(out)
	default:
		b.WriteString(`<?xml version="1.0"?><rss version="2.0"><channel><title>` + name + `</title>`)
		for _, e := range entries {
			date := ""
			if e.day != "" {
				date = `<pubDate>` + e.day + `T09:00:00Z</pubDate>`
			}
			b.WriteString(`<item><title>` + e.title + `</title><link>` + strings.ReplaceAll(e.link, "&", "&amp;") + `</link>` + date + `</item>`)
		}
		b.WriteString(`</channel></rss>`)
	}
	return b.String()
}
