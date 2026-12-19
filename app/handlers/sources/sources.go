package sources

import (
	"context"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
	"app/newsletters"
)

func Index(r *web.Request) *web.Response {
	reader := models.CurrentUser(r)
	props := inertia.Props{
		"sources": inertia.Lazy(func(ctx context.Context) ([]actions.Source, error) {
			return actions.Sources(ctx, reader.ID)
		}),
		"pendingFetches": pendingFetches(reader),
	}
	switch r.URL.Query().Get("view") {
	case "newsletters":
		props = inertia.Props{"newsletters": inertia.Lazy(func(ctx context.Context) (newsletters.SourceGroups, error) {
			return newsletters.ListSources(ctx, reader.ID)
		})}
	case "recommendations":
		props["recommendations"] = inertia.Lazy(func(ctx context.Context) (actions.RecommendationsDraft, error) {
			return actions.DraftRecommendations(ctx, reader.ID)
		})
	}
	return inertia.Render("Sources/Index", props)
}

func Show(r *web.Request) *web.Response {
	reader := models.CurrentUser(r)
	rkey := r.PathValue("rkey")
	return inertia.Render("Sources/Show", inertia.Props{
		"rkey": rkey,
		"source": inertia.Lazy(func(ctx context.Context) (*actions.SourceDetail, error) {
			return actions.FindSource(ctx, reader.ID, rkey)
		}),
		"entries": inertia.Defer(func(ctx context.Context) ([]actions.SourceEntry, error) {
			return actions.SourceEntries(ctx, reader.ID, rkey)
		}),
		"pendingFetches": pendingFetches(reader),
	})
}

func pendingFetches(reader *models.User) *inertia.Prop {
	return inertia.Lazy(func(ctx context.Context) (int64, error) {
		return actions.PendingFetches(ctx, reader.ID)
	})
}
