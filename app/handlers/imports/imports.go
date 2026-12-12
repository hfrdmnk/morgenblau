package imports

import (
	"context"
	"fmt"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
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

func (f *batch) Rules() validation.Rules {
	between := fmt.Sprintf("Import between 1 and %d sources per batch", actions.MaxImportBatch)
	return validation.For(f, rule.Field(&f.Sources,
		rule.Required.Message(between),
		rule.Max(actions.MaxImportBatch).Message(between),
	))
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[batch]()
	if err != nil {
		return web.Fail(err)
	}
	result, err := actions.ImportSources(r, models.CurrentUser(r), atsession.From(r), pds.Gate{Repo: pds.ReaderRepo{Reader: models.CurrentUser(r)}}, form.Sources)
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "imported", result)
	return web.Back()
}
