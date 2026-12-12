package generalsettings

import (
	"context"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
)

func Show(r *web.Request) *web.Response {
	reader := models.CurrentUser(r)
	return inertia.Render("Settings/General", inertia.Props{
		"privateStorage": inertia.Defer(func(ctx context.Context) (actions.PrivateStorage, error) {
			return actions.PrivateStorageOf(ctx, reader)
		}),
	})
}
