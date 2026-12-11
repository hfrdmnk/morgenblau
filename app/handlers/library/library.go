package library

import (
	"context"
	"slices"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
	"app/newsletters"
)

func Index(r *web.Request) *web.Response {
	reader := models.CurrentUser(r)
	listing, page := listingOf(r.URL.Query()), r.Page(PageSize)
	return inertia.Render("Library/Index", inertia.Props{
		"saves": inertia.Scroll(func(ctx context.Context) (any, error) {
			return Page(ctx, reader.ID, listing, page)
		}),
		"saveCount": inertia.Lazy(func(ctx context.Context) (int, error) { return Count(ctx, reader.ID) }),
		"tags":      inertia.Lazy(func(ctx context.Context) ([]string, error) { return Tags(ctx, reader.ID) }),
	}).WithHeader("Cache-Control", "private, no-store")
}

func Saves(ctx context.Context, userID int64) ([]actions.LibrarySave, error) {
	saves, err := actions.URLSaves(ctx, userID)
	if err != nil {
		return nil, err
	}
	letters, err := newsletters.Saves(ctx, userID)
	if err != nil {
		return nil, err
	}
	return merged(saves, letters), nil
}

func merged(saves []actions.LibrarySave, letters []newsletters.SaveItem) []actions.LibrarySave {
	for _, letter := range letters {
		saves = append(saves, newsletterSave(letter))
	}
	slices.SortStableFunc(saves, func(a, b actions.LibrarySave) int { return b.SavedAt.Compare(a.SavedAt) })
	return saves
}

func newsletterSave(item newsletters.SaveItem) actions.LibrarySave {
	return actions.LibrarySave{
		Kind:      "newsletter",
		ID:        item.ID,
		MessageID: item.MessageID,
		CreatedAt: item.CreatedAt.UTC().Format(time.RFC3339),
		Title:     item.Title,
		EntrySlug: item.EntrySlug,
		Tags:      item.Tags,
		Source:    &actions.SaveSource{Kind: "newsletter", ID: item.Source.ID, Title: item.Source.Title},
		Minutes:   actions.ReadingMinutes(item.Text),
		SavedAt:   item.CreatedAt,
	}
}
