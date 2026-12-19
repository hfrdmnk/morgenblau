package recommendationfollows

import (
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/atsession"
	"app/models"
	"app/pds"
)

type follow struct {
	Sources []string `json:"sources"`
}

func (f *follow) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Sources, rule.Required, rule.Max(25)))
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[follow]()
	if err != nil {
		return web.Fail(err)
	}
	reader := models.CurrentUser(r)
	result, err := actions.FollowRecommendations(r, reader, atsession.From(r), pds.Gate{Repo: pds.ReaderRepo{Reader: reader}}, r.PathValue("did"), form.Sources)
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "followed", result)
	return web.Back()
}
