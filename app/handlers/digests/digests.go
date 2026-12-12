package digests

import (
	"context"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
	"app/newsletters"
)

type Digest struct {
	Date               string `json:"date"`
	Entries            []any  `json:"entries"`
	HasActiveJob       bool   `json:"hasActiveJob"`
	StorageCheckFailed bool   `json:"storageCheckFailed"`
}

type day struct {
	Date string `json:"date"`
}

func Index(r *web.Request) *web.Response {
	query, err := r.Query[day]()
	if err != nil {
		return web.Fail(err)
	}
	reader, zone := models.CurrentUser(r), r.Header.Get("X-Timezone")
	return inertia.Render("Digest/Index", inertia.Props{
		"digest": inertia.Defer(func(ctx context.Context) (Digest, error) {
			digest, err := Day(ctx, reader.ID, query.Date, zone)
			if err != nil {
				return digest, err
			}
			digest.StorageCheckFailed, err = actions.StorageCheckFailed(ctx, reader)
			return digest, err
		}),
		"hasSources": inertia.Defer(func(ctx context.Context) (bool, error) {
			return HasSources(ctx, reader.ID)
		}),
	}).WithHeader("Cache-Control", "private, no-store")
}

func Day(ctx context.Context, userID int64, requested, zone string) (Digest, error) {
	shown, start, end := actions.DigestDay(requested, zone, date.Now(ctx))
	run, err := actions.ActiveRun(ctx, userID)
	if err != nil {
		return Digest{}, err
	}
	posts, err := actions.DigestEntries(ctx, userID, start, end)
	if err != nil {
		return Digest{}, err
	}
	issues, err := newsletters.DigestEntries(ctx, userID, start, end)
	if err != nil {
		return Digest{}, err
	}
	listed := actions.ListedPosts(posts)
	for _, issue := range issues {
		listed = append(listed, actions.Listed{At: issue.PublishedAt, Primary: issue.Source.Primary, Entry: issue})
	}
	return Digest{Date: shown, Entries: actions.DigestOrder(listed), HasActiveJob: run != nil}, nil
}

func HasSources(ctx context.Context, userID int64) (bool, error) {
	feeds, err := model.Query[models.Subscription]().WhereEq("user_id", userID).Exists(ctx)
	if err != nil || feeds {
		return feeds, err
	}
	groups, err := newsletters.ListSources(ctx, userID)
	return len(groups.Active) > 0, err
}
