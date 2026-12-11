package library

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strings"
	"unicode"

	"go.laravel.com/db"
	"go.laravel.com/pagination"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"

	"app/actions"
	"app/newsletters"
)

const PageSize = 40

type Listing struct {
	Sort  string
	Query string
}

func listingOf(query url.Values) Listing {
	if query.Get("view") != "everything" {
		return Listing{Sort: "time"}
	}
	sort := query.Get("sort")
	if sort != "site" && sort != "time" {
		sort = "title"
	}
	return Listing{Sort: sort, Query: query.Get("q")}
}

func Page(ctx context.Context, userID int64, listing Listing, page pagination.Page) (*pagination.Paginator[actions.LibrarySave], error) {
	urlSaves, err := actions.URLSaveList(ctx, userID)
	if err != nil {
		return nil, err
	}
	letters, err := newsletters.SaveList(ctx, userID)
	if err != nil {
		return nil, err
	}
	found := listing.Apply(merged(urlSaves, letters))
	from := min(page.Offset(), len(found))
	items := slices.Clone(found[from:min(from+max(page.Size, 1), len(found))])
	if err := addMinutes(ctx, userID, items); err != nil {
		return nil, err
	}
	return pagination.New(items, len(found), page), nil
}

func Count(ctx context.Context, userID int64) (int, error) {
	urlSaves, err := db.Table("saves").WhereEq("user_id", userID).Count(ctx)
	if err != nil {
		return 0, err
	}
	letters, err := newsletters.SaveCount(ctx, userID)
	return urlSaves + letters, err
}

func Tags(ctx context.Context, userID int64) ([]string, error) {
	lists, err := actions.SaveTagLists(ctx, userID)
	if err != nil {
		return nil, err
	}
	private, err := newsletters.SaveTags(ctx, userID)
	if err != nil {
		return nil, err
	}
	type counted struct {
		tag   string
		count int
	}
	var tags []*counted
	byKey := map[string]*counted{}
	for _, tag := range slices.Concat(append(lists, private)...) {
		key := tagKey(tag)
		if byKey[key] == nil {
			byKey[key] = &counted{tag: tag}
			tags = append(tags, byKey[key])
		}
		byKey[key].count++
	}
	collator := titleCollator()
	slices.SortStableFunc(tags, func(a, b *counted) int {
		return cmp.Or(b.count-a.count, collator.CompareString(a.tag, b.tag))
	})
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		out = append(out, tag.tag)
	}
	return out, nil
}

func addMinutes(ctx context.Context, userID int64, saves []actions.LibrarySave) error {
	var rkeys, ids []string
	for _, save := range saves {
		if save.Kind == "newsletter" {
			ids = append(ids, save.ID)
		} else {
			rkeys = append(rkeys, save.Rkey)
		}
	}
	minutes, err := actions.URLSaveMinutes(ctx, userID, rkeys)
	if err != nil {
		return err
	}
	texts, err := newsletters.SaveTexts(ctx, userID, ids)
	if err != nil {
		return err
	}
	for i, save := range saves {
		if save.Kind == "newsletter" {
			saves[i].Minutes = actions.ReadingMinutes(texts[save.ID])
		} else {
			saves[i].Minutes = minutes[save.Rkey]
		}
	}
	return nil
}

func (l Listing) Apply(saves []actions.LibrarySave) []actions.LibrarySave {
	query := parseQuery(l.Query, vocabularyOf(saves))
	found := slices.DeleteFunc(slices.Clone(saves), func(save actions.LibrarySave) bool { return !query.matches(save) })
	collator := titleCollator()
	switch l.Sort {
	case "title":
		slices.SortStableFunc(found, func(a, b actions.LibrarySave) int {
			return collator.CompareString(saveTitle(a), saveTitle(b))
		})
	case "site":
		slices.SortStableFunc(found, func(a, b actions.LibrarySave) int {
			return collator.CompareString(sourceLabel(a), sourceLabel(b))
		})
	}
	return found
}

func titleCollator() *collate.Collator {
	return collate.New(language.Und, collate.IgnoreCase, collate.IgnoreDiacritics, collate.Numeric)
}

func saveTitle(save actions.LibrarySave) string {
	return cmp.Or(save.Title, "Untitled")
}

func saveHost(save actions.LibrarySave) string {
	if save.Kind == "newsletter" {
		return ""
	}
	parsed, err := url.Parse(save.ItemURL)
	if err != nil || parsed.Hostname() == "" {
		return save.ItemURL
	}
	return strings.TrimPrefix(strings.ToLower(parsed.Hostname()), "www.")
}

func sourceLabel(save actions.LibrarySave) string {
	var title string
	if save.Source != nil && save.Source.Title != nil {
		title = *save.Source.Title
	}
	return cmp.Or(title, saveHost(save), "Newsletter")
}

func fold(text string) string {
	return strings.ToLower(strings.Map(func(r rune) rune {
		if unicode.Is(unicode.M, r) {
			return -1
		}
		return r
	}, norm.NFD.String(text)))
}

func tagKey(tag string) string {
	return strings.Join(strings.Fields(fold(tag)), " ")
}

func vocabularyOf(saves []actions.LibrarySave) map[string]bool {
	vocabulary := map[string]bool{}
	for _, save := range saves {
		for _, tag := range save.Tags {
			vocabulary[tagKey(tag)] = true
		}
	}
	return vocabulary
}

type parsedQuery struct {
	tags  []string
	words []string
}

func parseQuery(query string, vocabulary map[string]bool) parsedQuery {
	tokens := strings.Fields(fold(query))
	var parsed parsedQuery
	for start := 0; start < len(tokens); start++ {
		if !strings.HasPrefix(tokens[start], "#") {
			parsed.words = append(parsed.words, tokens[start])
			continue
		}
		tagUntil := func(end int) string { return strings.Join(tokens[start:end+1], " ")[1:] }
		end := start
		for next := start + 1; next < len(tokens); next++ {
			if vocabulary[tagUntil(next)] {
				end = next
			}
		}
		if tag := tagUntil(end); tag != "" {
			parsed.tags = append(parsed.tags, tag)
		}
		start = end
	}
	return parsed
}

func (q parsedQuery) matches(save actions.LibrarySave) bool {
	tags := make([]string, 0, len(save.Tags))
	for _, tag := range save.Tags {
		tags = append(tags, tagKey(tag))
	}
	text := fold(strings.Join(append([]string{saveTitle(save), sourceLabel(save), saveHost(save)}, save.Tags...), " "))
	for _, word := range q.words {
		if !strings.Contains(text, word) {
			return false
		}
	}
	for _, tag := range q.tags {
		if !slices.Contains(tags, tag) {
			return false
		}
	}
	return true
}
