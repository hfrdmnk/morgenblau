package actions

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/bluesky-social/indigo/atproto/atclient"
	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"golang.org/x/net/html"

	"app/atprepo"
	"app/atsession"
	"app/lexicon"
	"app/models"
	"app/pds"
)

type Saved struct {
	Rkey string   `json:"rkey"`
	Tags []string `json:"tags"`
}

type LibrarySave struct {
	Kind        string      `json:"kind,omitempty"`
	ID          string      `json:"id,omitempty"`
	MessageID   string      `json:"messageId,omitempty"`
	URI         string      `json:"uri,omitempty"`
	Rkey        string      `json:"rkey,omitempty"`
	ItemURL     string      `json:"itemUrl,omitempty"`
	FeedURL     string      `json:"feedUrl,omitempty"`
	CreatedAt   string      `json:"createdAt"`
	Title       string      `json:"title,omitempty"`
	TargetURL   string      `json:"targetUrl,omitempty"`
	EntrySlug   string      `json:"entrySlug,omitempty"`
	Tags        []string    `json:"tags,omitempty"`
	Source      *SaveSource `json:"source,omitempty"`
	ContentType string      `json:"contentType,omitempty"`
	Minutes     int         `json:"minutes,omitzero"`
	SavedAt     time.Time   `json:"-"`
}

type SaveSource struct {
	Kind       string  `json:"kind,omitempty"`
	ID         string  `json:"id,omitempty"`
	FeedURL    string  `json:"feedUrl,omitempty"`
	Title      *string `json:"title"`
	SiteURL    *string `json:"siteUrl"`
	FaviconURL *string `json:"faviconUrl"`
	Rkey       string  `json:"rkey,omitempty"`
}

func SaveURL(ctx context.Context, reader *models.User, sess *atsession.Session, repo pds.Repo, itemURL, feedURL string) (Saved, error) {
	itemURL, feedURL = strings.TrimSpace(itemURL), strings.TrimSpace(feedURL)
	existing, err := saveBy(ctx, reader.ID, "item_url", itemURL)
	if err != nil || existing != nil {
		return savedOf(existing), err
	}

	now := date.Now(ctx).UTC().Truncate(time.Second)
	record := map[string]any{"itemUrl": itemURL, "createdAt": now.Format(time.RFC3339)}
	if feedURL != "" {
		record["feedUrl"] = feedURL
	}
	if err := lexicon.ValidateRecord(lexicon.Save, record); err != nil {
		slog.WarnContext(ctx, "save: record failed lexicon validation", "err", err)
		return Saved{}, invalidRecord()
	}
	ref, err := pds.CommitThenMirror(ctx, reader, "save", func() (*atprepo.RecordRef, error) {
		ref, err := repo.CreateRecord(ctx, sess, syntax.NSID(lexicon.Save), record)
		if err != nil {
			slog.WarnContext(ctx, "save: PDS create failed", "err", err)
			return nil, upstream(upstreamPDSError)
		}
		return ref, nil
	}, func(ref *atprepo.RecordRef) error {
		_, err := db.Table("saves").UpsertSet(ctx,
			[]db.Values{{
				"user_id":    reader.ID,
				"rkey":       atprepo.RkeyFromATURI(ref.URI),
				"at_uri":     ref.URI,
				"item_url":   itemURL,
				"feed_url":   nilIfEmpty(feedURL),
				"tags":       db.NewJSON([]string{}),
				"created_at": now,
				"updated_at": now,
			}},
			[]string{"user_id", "rkey"},
			db.Values{
				"at_uri":     db.Excluded("at_uri"),
				"item_url":   db.Excluded("item_url"),
				"feed_url":   db.Excluded("feed_url"),
				"updated_at": db.Excluded("updated_at"),
			},
		)
		return err
	})
	if err != nil {
		return Saved{}, err
	}
	return Saved{Rkey: atprepo.RkeyFromATURI(ref.URI), Tags: []string{}}, nil
}

func TagSave(ctx context.Context, reader *models.User, sess *atsession.Session, repo pds.Repo, rkey string, tags []string) (Saved, error) {
	row, err := saveBy(ctx, reader.ID, "rkey", rkey)
	if err != nil {
		return Saved{}, err
	}
	if row == nil {
		return Saved{}, notFound()
	}
	current, err := repo.GetRecord(ctx, sess, syntax.NSID(lexicon.Save), syntax.RecordKey(rkey))
	if err != nil {
		slog.WarnContext(ctx, "tag save: PDS read failed", "err", err)
		return Saved{}, upstream(upstreamPDSError)
	}

	tagList := normalizeTags(tags)
	record := make(map[string]any, len(current.Value)+1)
	for key, value := range current.Value {
		record[key] = value
	}
	delete(record, "tags")
	if len(tagList) > 0 {
		record["tags"] = tagList
	}
	if err := lexicon.ValidateRecord(lexicon.Save, record); err != nil {
		slog.WarnContext(ctx, "tag save: record failed lexicon validation", "err", err)
		return Saved{}, invalidRecord()
	}
	_, err = pds.CommitThenMirror(ctx, reader, "tag save", func() (*atprepo.RecordRef, error) {
		ref, err := repo.PutRecordIfCID(ctx, sess, syntax.NSID(lexicon.Save), rkey, record, current.CID)
		if isSwapConflict(err) {
			return nil, &Failure{Status: http.StatusConflict, Code: "conflict", Message: "This save changed elsewhere. Try again."}
		}
		if err != nil {
			slog.WarnContext(ctx, "tag save: PDS put failed", "err", err)
			return nil, upstream(upstreamPDSError)
		}
		return ref, nil
	}, func(ref *atprepo.RecordRef) error {
		_, err := model.Query[models.Save]().WhereEq("user_id", reader.ID).WhereEq("rkey", rkey).Update(ctx, db.Values{
			"at_uri":     ref.URI,
			"tags":       db.NewJSON(tagList),
			"updated_at": date.Now(ctx).UTC(),
		})
		return err
	})
	if err != nil {
		return Saved{}, err
	}
	return Saved{Rkey: rkey, Tags: tagList}, nil
}

func RemoveSave(ctx context.Context, reader *models.User, sess *atsession.Session, repo pds.Repo, rkey string) error {
	row, err := saveBy(ctx, reader.ID, "rkey", rkey)
	if err != nil {
		return err
	}
	if row == nil {
		return notFound()
	}
	_, err = pds.CommitThenMirror(ctx, reader, "remove save", func() (struct{}, error) {
		if err := repo.DeleteRecord(ctx, sess, syntax.NSID(lexicon.Save), rkey); err != nil {
			slog.WarnContext(ctx, "remove save: PDS delete failed", "err", err)
			return struct{}{}, upstream(upstreamPDSError)
		}
		return struct{}{}, nil
	}, func(struct{}) error {
		_, err := model.Query[models.Save]().WhereEq("user_id", reader.ID).WhereEq("rkey", rkey).Delete(ctx)
		return err
	})
	return err
}

func SaveTagLists(ctx context.Context, userID int64) ([][]string, error) {
	lists, err := model.Query[models.Save]().WhereEq("user_id", userID).OrderBy("rkey").Pluck[db.JSON[[]string]](ctx, "tags")
	if err != nil {
		return nil, err
	}
	return listValues(lists), nil
}

func DistinctTags(lists ...[]string) []string {
	seen := map[string]struct{}{}
	out := []string{}
	for _, tag := range slices.Concat(lists...) {
		key := strings.ToLower(tag)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, tag)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}

func listValues(lists []db.JSON[[]string]) [][]string {
	out := make([][]string, 0, len(lists))
	for _, list := range lists {
		out = append(out, list.V)
	}
	return out
}

func saveBy(ctx context.Context, userID int64, column, value string) (*models.Save, error) {
	row, err := model.Query[models.Save]().WhereEq("user_id", userID).WhereEq(column, value).First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func savedOf(row *models.Save) Saved {
	if row == nil {
		return Saved{}
	}
	tags := row.Tags.V
	if tags == nil {
		tags = []string{}
	}
	return Saved{Rkey: row.Rkey, Tags: tags}
}

func isSwapConflict(err error) bool {
	var apiErr *atclient.APIError
	return errors.As(err, &apiErr) && apiErr.Name == "InvalidSwap"
}

type urlSaveRow struct {
	Rkey              string
	AtURI             string `db:"at_uri"`
	ItemURL           string `db:"item_url"`
	FeedURL           *string
	Tags              db.JSON[[]string]
	CreatedAt         time.Time
	EntryTitle        *string
	EntrySlug         *string
	EntryURL          *string `db:"entry_url"`
	EntryFeedURL      *string `db:"entry_feed_url"`
	EntryContentHTML  *string `db:"entry_content_html"`
	EntryBody         *string
	EntryContentType  *string
	CatalogTitle      *string
	FeedSiteURL       *string `db:"feed_site_url"`
	FeedIconURL       *string `db:"feed_icon_url"`
	SubscriptionTitle *string
	SubscriptionRkey  *string
}

func URLSaves(ctx context.Context, userID int64) ([]LibrarySave, error) {
	return urlSaves(ctx, urlSaveQuery(userID), true)
}

func URLSaveList(ctx context.Context, userID int64) ([]LibrarySave, error) {
	return urlSaves(ctx, urlSaveQuery(userID), false)
}

func URLSaveMinutes(ctx context.Context, userID int64, rkeys []string) (map[string]int, error) {
	if len(rkeys) == 0 {
		return map[string]int{}, nil
	}
	saves, err := urlSaves(ctx, urlSaveQuery(userID).WhereIn("s.rkey", rkeys), true)
	if err != nil {
		return nil, err
	}
	minutes := make(map[string]int, len(saves))
	for _, save := range saves {
		minutes[save.Rkey] = save.Minutes
	}
	return minutes, nil
}

func urlSaveQuery(userID int64) *db.Query {
	followed := db.Table("subscriptions as o").
		SelectRaw("count(*)").
		WhereColumn("o.user_id", "=", "s.user_id").
		WhereColumn("o.feed_id", "=", "c.feed_id")
	match := db.Table("feed_entries as c").
		Select("c.id").
		WhereColumn("c.url", "=", "s.item_url").
		OrderBySubDesc(followed).
		OrderByRaw("c.published_at desc nulls last").
		OrderByDesc("c.id").
		Limit(1)
	return db.Table("saves as s").
		LeftJoinOn("feed_entries as e", func(q *db.Query) *db.Query { return q.WhereEq("e.id", match) }).
		LeftJoin("feeds as f", "f.id", "=", "e.feed_id").
		LeftJoinOn("subscriptions as sub", func(q *db.Query) *db.Query {
			return q.WhereColumn("sub.user_id", "=", "s.user_id").WhereColumn("sub.feed_id", "=", "e.feed_id")
		}).
		WhereEq("s.user_id", userID)
}

func urlSaves(ctx context.Context, query *db.Query, withBodies bool) ([]LibrarySave, error) {
	columns := []string{
		"s.rkey", "s.at_uri", "s.item_url", "s.feed_url", "s.tags", "s.created_at",
		"e.title as entry_title", "e.slug as entry_slug", "e.url as entry_url", "f.feed_url as entry_feed_url",
		"e.content_type as entry_content_type",
		"f.title as catalog_title", "f.site_url as feed_site_url", "f.icon_url as feed_icon_url",
		"sub.title as subscription_title", "sub.rkey as subscription_rkey",
	}
	if withBodies {
		columns = append(columns, "e.content_html as entry_content_html", "e.extracted_body as entry_body")
	}
	rows, err := query.Select(columns...).
		OrderByDesc("s.created_at").
		OrderByDesc("s.rkey").
		Get[urlSaveRow](ctx)
	if err != nil {
		return nil, err
	}
	saves := make([]LibrarySave, 0, len(rows))
	for _, row := range rows {
		saves = append(saves, row.librarySave())
	}
	return saves, nil
}

func (row urlSaveRow) librarySave() LibrarySave {
	save := LibrarySave{
		URI:       row.AtURI,
		Rkey:      row.Rkey,
		ItemURL:   row.ItemURL,
		FeedURL:   cmp.Or(deref(row.FeedURL), deref(row.EntryFeedURL)),
		CreatedAt: row.CreatedAt.UTC().Format(time.RFC3339),
		Title:     deref(row.EntryTitle),
		TargetURL: deref(row.EntryURL),
		EntrySlug: deref(row.EntrySlug),
		Tags:      row.Tags.V,
		SavedAt:   row.CreatedAt,
	}
	if row.EntrySlug == nil {
		return save
	}
	title := row.SubscriptionTitle
	if deref(title) == "" {
		title = row.CatalogTitle
	}
	var favicon *string
	if deref(row.FeedIconURL) != "" {
		favicon = row.FeedIconURL
	}
	save.Source = &SaveSource{
		FeedURL:    deref(row.EntryFeedURL),
		Title:      title,
		SiteURL:    row.FeedSiteURL,
		FaviconURL: favicon,
		Rkey:       deref(row.SubscriptionRkey),
	}
	save.ContentType = deref(row.EntryContentType)
	if save.ContentType != "video" {
		article := articleChoice(save.ContentType, save.TargetURL, deref(row.FeedSiteURL), row.EntryContentHTML, row.EntryBody, false)
		save.Minutes = ReadingMinutes(htmlText(deref(shownBody(row.EntryContentHTML, row.EntryBody, article))))
	}
	return save
}

const wordsPerMinute = 220

var blockElements = map[string]bool{
	"p": true, "div": true, "li": true, "br": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"blockquote": true, "figcaption": true, "tr": true, "td": true, "th": true, "pre": true, "section": true, "article": true,
}

func ReadingMinutes(text string) int {
	return (len(strings.Fields(text)) + wordsPerMinute - 1) / wordsPerMinute
}

func htmlText(body string) string {
	var b strings.Builder
	skip := 0
	z := html.NewTokenizer(strings.NewReader(body))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return b.String()
		case html.TextToken:
			if skip == 0 {
				b.WriteString(z.Token().Data)
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			switch tag := string(name); {
			case tag == "script" || tag == "style":
				skip++
			case blockElements[tag]:
				b.WriteByte(' ')
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			switch tag := string(name); {
			case (tag == "script" || tag == "style") && skip > 0:
				skip--
			case blockElements[tag]:
				b.WriteByte(' ')
			}
		}
	}
}
