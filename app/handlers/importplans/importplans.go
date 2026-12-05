package importplans

import (
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/atsession"
)

type source struct {
	Provider string `json:"provider"`
	OPML     string `json:"opml"`
	CSV      string `json:"csv"`
}

func (f *source) Rules() validation.Rules {
	const choose = "Choose OPML, YouTube, Skyreader, or Glean"
	return validation.For(f, rule.Field(&f.Provider,
		rule.Required.Message(choose),
		rule.In("opml", "youtube", "skyreader", "glean").Message(choose),
	))
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[source]()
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
