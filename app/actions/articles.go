package actions

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.laravel.com/db"
	"golang.org/x/net/html"
	"golang.org/x/net/publicsuffix"
)

type Article struct {
	Body      *string `json:"body"`
	Preferred bool    `json:"preferred"`
	Check     bool    `json:"check"`
}

const (
	completeFeedWords  = 250
	fullerArticleRatio = 1.5
	tinyFeedWords      = 20
	sharedWordsShare   = 0.3
	feedBlockLead      = 8
	trailingLinkWords  = 10
)

var (
	truncatedEndings = []string{"…", "...", "[…]", "[...]"}
	truncatedPhrases = []string{"read more", "continue reading", "keep reading", "read the full", "appeared first on"}
)

func articleChoice(contentType, entryURL, siteURL string, feedBody, extractedBody *string, sharedPage bool) *Article {
	if !isWebArticle(contentType, entryURL) {
		return nil
	}
	feedHTML, extracted := deref(feedBody), deref(extractedBody)
	choice := &Article{}
	if extracted != "" {
		choice.Body = extractedBody
	}
	switch {
	case sharedPage || linksElsewhere(feedHTML, entryURL, siteURL):
	case extracted == "":
		choice.Check = feedLooksPartial(feedHTML, entryURL)
	default:
		choice.Preferred = extractionIsFuller(feedHTML, extracted, entryURL)
	}
	return choice
}

func shownBody(feedBody, extractedBody *string, article *Article) *string {
	if deref(extractedBody) != "" && (article == nil || article.Preferred) {
		return extractedBody
	}
	return feedBody
}

func sharesItsPage(ctx context.Context, row postRow) (bool, error) {
	if !isWebArticle(row.ContentType, row.URL) {
		return false, nil
	}
	count, err := db.Table("feed_entries").WhereEq("feed_id", row.FeedID).WhereEq("url", row.URL).Count(ctx)
	return count > 1, err
}

func isWebArticle(contentType, rawURL string) bool {
	u, err := url.Parse(rawURL)
	return contentType == "blogpost" && err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

func linksElsewhere(feedHTML, entryURL, siteURL string) bool {
	entry, site := registrableDomain(entryURL), registrableDomain(siteURL)
	return entry != "" && site != "" && entry != site && len(textWords(feedHTML)) >= tinyFeedWords
}

func registrableDomain(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if domain, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return domain
	}
	return host
}

func feedLooksPartial(feedHTML, entryURL string) bool {
	if len(textWords(feedHTML)) < completeFeedWords || endsTruncated(feedHTML) {
		return true
	}
	text := strings.ToLower(strings.Join(strings.Fields(htmlText(feedHTML)), " "))
	tail := text[max(0, len(text)-200):]
	for _, phrase := range truncatedPhrases {
		if strings.Contains(tail, phrase) {
			return true
		}
	}
	return endsLinkingTo(feedHTML, entryURL)
}

func endsTruncated(feedHTML string) bool {
	text := strings.TrimSpace(htmlText(feedHTML))
	for _, ending := range truncatedEndings {
		if strings.HasSuffix(text, ending) {
			return true
		}
	}
	return false
}

func endsLinkingTo(feedHTML, entryURL string) bool {
	entry, err := url.Parse(entryURL)
	if err != nil {
		return false
	}
	lastHref, wordsAfter := "", 0
	z := html.NewTokenizer(strings.NewReader(feedHTML))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return lastHref != "" && wordsAfter <= trailingLinkWords && samePage(entry, lastHref)
		case html.StartTagToken:
			name, hasAttr := z.TagName()
			if string(name) != "a" {
				continue
			}
			lastHref, wordsAfter = "", 0
			for hasAttr {
				var key, value []byte
				key, value, hasAttr = z.TagAttr()
				if string(key) == "href" {
					lastHref = string(value)
				}
			}
		case html.TextToken:
			wordsAfter += len(strings.Fields(string(z.Text())))
		}
	}
}

func samePage(entry *url.URL, href string) bool {
	link, err := entry.Parse(href)
	if err != nil {
		return false
	}
	page := func(u *url.URL) string { return strings.ToLower(u.Host) + strings.TrimSuffix(u.Path, "/") }
	return page(link) == page(entry)
}

func extractionIsFuller(feedHTML, extractedHTML, entryURL string) bool {
	feed, full := textWords(feedHTML), textWords(extractedHTML)
	if float64(len(full)) < fullerArticleRatio*float64(len(feed)) {
		return false
	}
	if len(feed) < tinyFeedWords && dropsAnImage(feedHTML, extractedHTML, entryURL) {
		return false
	}
	if !endsTruncated(feedHTML) && wrappedInChrome(feed, full) {
		return false
	}
	if len(feed) < tinyFeedWords {
		return len(full) > len(feed)
	}
	return sharedShare(feed, full) >= sharedWordsShare
}

func wrappedInChrome(feed, full []string) bool {
	lead := min(feedBlockLead, len(feed))
	if lead == 0 {
		return false
	}
	for start := 0; start+lead <= len(full); start++ {
		if !slices.Equal(full[start:start+lead], feed[:lead]) {
			continue
		}
		matched := lead
		for matched < len(feed) && start+matched < len(full) && full[start+matched] == feed[matched] {
			matched++
		}
		after := len(full) - start - matched
		return matched*10 >= len(feed)*9 && start < len(feed) && after < len(feed)
	}
	return false
}

func dropsAnImage(feedHTML, extractedHTML, entryURL string) bool {
	kept := imagePaths(extractedHTML, entryURL)
	for path := range imagePaths(feedHTML, entryURL) {
		if !kept[path] {
			return true
		}
	}
	return false
}

func imagePaths(body, entryURL string) map[string]bool {
	base, err := url.Parse(entryURL)
	if err != nil {
		return nil
	}
	paths := map[string]bool{}
	z := html.NewTokenizer(strings.NewReader(body))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return paths
		case html.StartTagToken, html.SelfClosingTagToken:
			name, hasAttr := z.TagName()
			if string(name) != "img" {
				continue
			}
			for hasAttr {
				var key, value []byte
				key, value, hasAttr = z.TagAttr()
				if src, err := base.Parse(string(value)); string(key) == "src" && err == nil {
					paths[src.Path] = true
				}
			}
		}
	}
}

func sharedShare(feed, full []string) float64 {
	present := make(map[string]bool, len(full))
	for _, word := range full {
		present[word] = true
	}
	distinct := map[string]bool{}
	for _, word := range feed {
		if utf8.RuneCountInString(word) >= 4 {
			distinct[word] = true
		}
	}
	if len(distinct) == 0 {
		return 1
	}
	shared := 0
	for word := range distinct {
		if present[word] {
			shared++
		}
	}
	return float64(shared) / float64(len(distinct))
}

func textWords(body string) []string {
	return strings.FieldsFunc(strings.ToLower(htmlText(body)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
}
