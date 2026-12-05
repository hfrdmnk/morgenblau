package actions

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/feedfinder"
	"app/models"
	"app/opml"
)

type PublicSource struct {
	Title       string   `json:"title"`
	Kind        string   `json:"kind"`
	FeedURL     string   `json:"feedUrl,omitempty"`
	Publication string   `json:"publication,omitempty"`
	SiteURL     string   `json:"siteUrl,omitempty"`
	Tags        []string `json:"tags"`
	Primary     bool     `json:"primary"`
}

const (
	PublicKindRSS     = "rss"
	PublicKindYouTube = "youtube"
)

func PublishedSources(ctx context.Context, did string) ([]PublicSource, bool, error) {
	reader, err := model.Query[models.User]().WhereEq("did", did).WhereEq("public_following", true).First(ctx)
	if db.IsNotFound(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	subs, err := model.Related[models.Subscription](&reader, "subscriptions").With("feed").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, false, err
	}
	slices.SortStableFunc(subs, func(a, b models.Subscription) int {
		return cmp.Compare(foldASCII(publicSortKey(a)), foldASCII(publicSortKey(b)))
	})
	sources := make([]PublicSource, 0, len(subs))
	for _, sub := range subs {
		sources = append(sources, publicSource(sub))
	}
	return sources, true, nil
}

func PublicOutlines(sources []PublicSource) []opml.Tagged {
	outlines := make([]opml.Tagged, 0, len(sources))
	for _, s := range sources {
		o := opml.Outline{Text: s.Title, Title: s.Title, Type: "rss", XMLURL: s.FeedURL, HTMLURL: s.SiteURL}
		if s.Kind == KindStandard {
			if s.SiteURL == "" {
				continue
			}
			o = opml.Outline{Text: s.Title, Title: s.Title, Type: "link", URL: s.SiteURL, HTMLURL: s.SiteURL}
		}
		outlines = append(outlines, opml.Tagged{Outline: o, Tags: s.Tags})
	}
	return outlines
}

func SetPublicFollowing(ctx context.Context, reader *models.User, enabled bool) error {
	_, err := model.Query[models.User]().WhereEq("id", reader.ID).Update(ctx, db.Values{"public_following": enabled, "updated_at": date.Now(ctx)})
	return err
}

func publicSortKey(sub models.Subscription) string {
	if title := deref(sub.Title); title != "" {
		return title
	}
	if sub.Feed.Title != nil {
		return *sub.Feed.Title
	}
	return sub.Feed.FeedURL
}

func publicSource(sub models.Subscription) PublicSource {
	feedURL := sub.Feed.FeedURL
	s := PublicSource{Kind: PublicKindRSS, SiteURL: deref(sub.Feed.SiteURL), Tags: sub.Tags.V, Primary: sub.IsPrimary}
	if s.Tags == nil {
		s.Tags = []string{}
	}
	if sub.Kind == KindStandard {
		s.Kind, s.Publication = KindStandard, feedURL
	} else {
		s.FeedURL = feedURL
		if feedfinder.IsYouTubeFeedURL(feedURL) {
			s.Kind = PublicKindYouTube
		}
	}
	for _, title := range []string{deref(sub.Title), deref(sub.Feed.Title), s.SiteURL, feedURL} {
		if title != "" {
			s.Title = title
			break
		}
	}
	return s
}

func foldASCII(s string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}
