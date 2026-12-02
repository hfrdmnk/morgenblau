package imports

import (
	"context"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/actions"
	"app/atprepo"
	"app/atsession"
	"app/models"
	"app/pds"
)

func Show(r *web.Request) *web.Response {
	reader := models.CurrentUser(r)
	return inertia.Render("Settings/Import", inertia.Props{
		"feeds": inertia.Optional(func(ctx context.Context) ([]actions.Source, error) {
			return actions.Sources(ctx, reader.ID)
		}),
		"pendingFetches": inertia.Lazy(func(ctx context.Context) (int64, error) {
			return actions.PendingFetches(ctx, reader.ID)
		}),
	})
}

type batch struct {
	Sources []actions.ImportSource `json:"sources"`
}

func Store(r *web.Request) *web.Response {
	form, err := r.Bind[batch]()
	if err != nil {
		return web.Fail(err)
	}
	result, err := actions.ImportSources(r, models.CurrentUser(r), atsession.From(r), pds.Gate{Repo: atprepo.SessionWriter{}}, form.Sources)
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "imported", result)
	return web.Back()
}
