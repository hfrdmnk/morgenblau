package entries

import (
	"context"
	"errors"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/actions"
	"app/handlers/transcripts"
	"app/models"
	"app/newsletters"
)

func Show(r *web.Request) *web.Response {
	reader, slug := models.CurrentUser(r), r.PathValue("slug")
	return inertia.Render("Entries/Show", inertia.Props{
		"slug": slug,
		"entry": inertia.Defer(func(ctx context.Context) (any, error) {
			return find(ctx, reader.ID, slug)
		}),
		"transcript": inertia.Optional(func(ctx context.Context) (transcripts.Transcript, error) {
			return transcripts.Find(ctx, reader.ID, slug)
		}).Rescue(),
	}).WithHeader("Cache-Control", "private, no-store")
}

func find(ctx context.Context, userID int64, slug string) (any, error) {
	issue, err := newsletters.MessageBySlug(ctx, userID, slug)
	if err == nil {
		return issue, nil
	}
	if !errors.Is(err, newsletters.ErrNotFound) {
		return nil, err
	}
	post, err := actions.ReaderEntry(ctx, userID, slug)
	if post == nil {
		return nil, err
	}
	return post, nil
}
