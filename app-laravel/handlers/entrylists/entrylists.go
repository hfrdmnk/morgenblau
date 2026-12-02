package entrylists

import (
	"context"
	"net/http"
	"regexp"

	"go.laravel.com/web"

	"app/actions"
	"app/handlers/catchups"
	"app/handlers/digests"
	"app/models"
	"app/newsletters"
)

type place struct {
	From     string `json:"from"`
	Timezone string `json:"timezone"`
}

type listed struct {
	EntrySlug string `json:"entrySlug"`
}

var (
	feedSource       = regexp.MustCompile(`^/sources/([^/?#\\]+)$`)
	newsletterSource = regexp.MustCompile(`^/sources/newsletters/([^/?#\\]+)$`)
)

func Index(r *web.Request) *web.Response {
	query, err := r.Query[place]()
	if err != nil {
		return web.Fail(err)
	}
	slugs, err := slugsFrom(r, models.CurrentUser(r).ID, query)
	if err != nil {
		return web.Fail(err)
	}
	if slugs == nil {
		return web.Abort(http.StatusNotFound)
	}
	entries := make([]listed, 0, len(slugs))
	for _, slug := range slugs {
		entries = append(entries, listed{EntrySlug: slug})
	}
	return web.JSON(map[string][]listed{"entries": entries}).WithHeader("Cache-Control", "private, no-store")
}

func slugsFrom(ctx context.Context, userID int64, query place) ([]string, error) {
	if match := newsletterSource.FindStringSubmatch(query.From); match != nil {
		issues, err := newsletters.SourceEntries(ctx, userID, match[1])
		if err != nil {
			return nil, err
		}
		out := []string{}
		for _, issue := range issues {
			out = append(out, issue.EntrySlug)
		}
		return out, nil
	}
	if match := feedSource.FindStringSubmatch(query.From); match != nil {
		return feedSourceSlugs(ctx, userID, match[1])
	}
	if query.From == "/catchup" {
		week, err := catchups.Week(ctx, userID, query.Timezone)
		return listedSlugs(week.Entries), err
	}
	if actions.IsDigestDate(query.From) {
		day, err := digests.Day(ctx, userID, query.From, query.Timezone)
		return listedSlugs(day.Entries), err
	}
	return nil, nil
}

func feedSourceSlugs(ctx context.Context, userID int64, rkey string) ([]string, error) {
	source, err := actions.FindSource(ctx, userID, rkey)
	if source == nil || err != nil {
		return nil, err
	}
	posts, err := actions.SourceEntries(ctx, userID, rkey)
	out := []string{}
	for _, post := range posts {
		out = append(out, post.EntrySlug)
	}
	return out, err
}

func listedSlugs(entries []any) []string {
	out := []string{}
	for _, entry := range entries {
		switch entry := entry.(type) {
		case actions.Entry:
			out = append(out, entry.EntrySlug)
		case newsletters.Entry:
			out = append(out, entry.EntrySlug)
		}
	}
	return out
}
