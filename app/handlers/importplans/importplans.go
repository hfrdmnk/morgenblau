package importplans

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/actions"
	"app/atsession"
)

type source struct {
	Provider string `json:"provider"`
	OPML     string `json:"opml"`
	CSV      string `json:"csv"`
}

func Store(r *web.Request) *web.Response {
	form, err := r.Bind[source]()
	if err != nil {
		return web.Fail(err)
	}
	plan, err := actions.PrepareImport(r, atsession.From(r), form.Provider, form.OPML, form.CSV)
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "importPlan", plan)
	return web.Back()
}
