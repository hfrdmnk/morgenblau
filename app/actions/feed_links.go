package actions

import (
	"cmp"
	"context"
	"net/url"
	"strings"

	"golang.org/x/net/html"

	"app/postkey"
)

func feedLinks(ctx context.Context, userID int64, row postRow) (map[string]string, error) {
	keys := siteLinkKeys(row)
	if len(keys) == 0 {
		return nil, nil
	}
	type linkable struct {
		Slug string
		URL  string `db:"url"`
	}
	posts, err := readablePosts(userID).WhereEq("e.feed_id", row.FeedID).Reselect("e.slug", "e.url").Get[linkable](ctx)
	if err != nil {
		return nil, err
	}
	slugs := make(map[string][]string, len(posts))
	for _, post := range posts {
		if u, err := url.Parse(post.URL); err == nil {
			key := untrackedKey(u)
			slugs[key] = append(slugs[key], post.Slug)
		}
	}
	links := map[string]string{}
	for href, key := range keys {
		if match := slugs[key]; len(match) == 1 && match[0] != row.Slug {
			links[href] = match[0]
		}
	}
	return links, nil
}

func siteLinkKeys(row postRow) map[string]string {
	base, err := url.Parse(row.URL)
	if err != nil {
		return nil
	}
	site := registrableDomain(cmp.Or(deref(row.SiteURL), row.URL))
	keys := map[string]string{}
	for _, href := range linkHrefs(deref(row.ContentHTML) + deref(row.ExtractedBody)) {
		link, err := base.Parse(strings.TrimSpace(href))
		if err == nil && link.Host != "" && registrableDomain(link.String()) == site {
			keys[href] = untrackedKey(link)
		}
	}
	return keys
}

func untrackedKey(u *url.URL) string {
	postkey.StripTracking(u)
	return postkey.FromURL(u)
}

func linkHrefs(body string) []string {
	var hrefs []string
	z := html.NewTokenizer(strings.NewReader(body))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return hrefs
		case html.StartTagToken:
			token := z.Token()
			if token.Data != "a" {
				continue
			}
			for _, attr := range token.Attr {
				if attr.Key == "href" {
					hrefs = append(hrefs, attr.Val)
				}
			}
		}
	}
}
