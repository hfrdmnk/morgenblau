package sitesection

import (
	"net"
	"net/url"
	"strings"
	"unicode"

	"github.com/PuerkitoBio/goquery"

	"app/postkey"
)

const nearestPagesAbove = 2

func Home(u *url.URL) bool { return strings.Trim(u.Path, "/") == "" }

func Within(sub, site *url.URL) bool { return strings.HasSuffix(host(sub), "."+host(site)) }

func Linked(page *goquery.Document, base *url.URL) []*url.URL {
	var sections []*url.URL
	seen := map[string]bool{}
	page.Find("a[href]").Each(func(_ int, a *goquery.Selection) {
		target, err := base.Parse(strings.TrimSpace(a.AttrOr("href", "")))
		if err != nil || (target.Scheme != "http" && target.Scheme != "https") || !leadsToABlog(base, target, a.Text()) {
			return
		}
		target.RawQuery, target.ForceQuery, target.Fragment = "", false, ""
		if key := postkey.FromURL(target); !seen[key] {
			seen[key] = true
			sections = append(sections, target)
		}
	})
	return sections
}

func leadsToABlog(home, target *url.URL, label string) bool {
	switch labelled := saysBlog(label); {
	case SameSite(target, home):
		return !Home(target) && (labelled || Name(strings.Trim(target.Path, "/")))
	case Within(target, home):
		first, _, _ := strings.Cut(host(target), ".")
		return labelled || Name(strings.Trim(target.Path, "/")) || (Home(target) && Name(first))
	default:
		return labelled
	}
}

func saysBlog(label string) bool {
	words := strings.FieldsFunc(strings.ToLower(label), func(r rune) bool { return !unicode.IsLetter(r) })
	return len(words) == 1 && (words[0] == "blog" || words[0] == "writing")
}

func Guesses(home *url.URL) []*url.URL {
	guesses := []*url.URL{at(home, "/blog"), at(home, "/writing")}
	if net.ParseIP(home.Hostname()) != nil || strings.HasPrefix(host(home), "blog.") {
		return guesses
	}
	subdomain := at(home, "/")
	subdomain.Host = "blog." + host(home)
	return append(guesses, subdomain)
}

func Above(page *url.URL) []*url.URL {
	segments := strings.Split(strings.Trim(page.EscapedPath(), "/"), "/")
	if Home(page) || Name(segments[len(segments)-1]) {
		return nil
	}
	end := ""
	if strings.HasSuffix(page.Path, "/") {
		end = "/"
	}
	var above []*url.URL
	for n := len(segments) - 1; n > 0 && len(above) < nearestPagesAbove; n-- {
		if dateArchive := strings.Trim(segments[n-1], "0123456789") == ""; !dateArchive {
			above = append(above, at(page, "/"+strings.Join(segments[:n], "/")+end))
		}
	}
	return append(above, at(page, "/"))
}

func at(site *url.URL, escapedPath string) *url.URL {
	return site.ResolveReference(&url.URL{Path: unescaped(escapedPath), RawPath: escapedPath})
}

func unescaped(path string) string {
	if plain, err := url.PathUnescape(path); err == nil {
		return plain
	}
	return path
}
