package usage

import (
	"context"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/actions"
	"app/newsletters"
)

func Index(r *web.Request) *web.Response {
	return inertia.Render("Admin/Index", inertia.Props{
		"usage": inertia.Defer(func(ctx context.Context) (actions.Usage, error) {
			counts, err := newsletters.ActiveSourcesByOwner(ctx)
			if err != nil {
				return actions.Usage{}, err
			}
			return actions.AdminUsage(ctx, counts)
		}),
	})
}
