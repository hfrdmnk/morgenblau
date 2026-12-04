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

type publicSourceRow struct {
	Kind         string
	FeedURL      string
	Title        *string
	IsPrimary    bool
	Tags         db.JSON[[]string]
	SiteURL      *string
	CatalogTitle *string
}

func PublishedSources(ctx context.Context, did string) ([]PublicSource, bool, error) {
	reader, err := model.Query[models.User]().WhereEq("did", did).WhereEq("public_following", true).First(ctx)
	if db.IsNotFound(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	rows, err := db.Table("subscriptions as s").
		Join("feeds as f", "f.id", "=", "s.feed_id").
		Select("s.kind", "f.feed_url", "s.title", "s.is_primary", "s.tags", "f.site_url", "f.title as catalog_title").
		WhereEq("s.user_id", reader.ID).
		OrderBy("s.id").
		Get[publicSourceRow](ctx)
	if err != nil {
		return nil, false, err
	}
	slices.SortStableFunc(rows, func(a, b publicSourceRow) int {
		return cmp.Compare(foldASCII(a.sortKey()), foldASCII(b.sortKey()))
	})
	sources := make([]PublicSource, 0, len(rows))
	for _, row := range rows {
		sources = append(sources, row.source())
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

func (row publicSourceRow) sortKey() string {
	if title := deref(row.Title); title != "" {
		return title
	}
	if row.CatalogTitle != nil {
		return *row.CatalogTitle
	}
	return row.FeedURL
}

func (row publicSourceRow) source() PublicSource {
	s := PublicSource{Kind: PublicKindRSS, SiteURL: deref(row.SiteURL), Tags: row.Tags.V, Primary: row.IsPrimary}
	if s.Tags == nil {
		s.Tags = []string{}
	}
	if row.Kind == KindStandard {
		s.Kind, s.Publication = KindStandard, row.FeedURL
	} else {
		s.FeedURL = row.FeedURL
		if feedfinder.IsYouTubeFeedURL(row.FeedURL) {
			s.Kind = PublicKindYouTube
		}
	}
	for _, title := range []string{deref(row.Title), deref(row.CatalogTitle), s.SiteURL, row.FeedURL} {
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
