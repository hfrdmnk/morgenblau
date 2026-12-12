package saves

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

func repo(r *web.Request) pds.Repo {
	return pds.Gate{Repo: pds.ReaderRepo{Reader: models.CurrentUser(r)}}
}

type newSave struct {
	ItemURL string `json:"itemUrl"`
	FeedURL string `json:"feedUrl"`
}

func (f *newSave) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.ItemURL, rule.Required.Message("itemUrl is required")))
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[newSave]()
	if err != nil {
		return web.Fail(err)
	}
	saved, err := actions.SaveURL(r, models.CurrentUser(r), atsession.From(r), repo(r), form.ItemURL, form.FeedURL)
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "saved", saved)
	return web.Back()
}

type tagChange struct {
	Tags *[]string `json:"tags"`
}

func Update(r *web.Request) *web.Response {
	form, err := r.Validate[tagChange]()
	if err != nil {
		return web.Fail(err)
	}
	if form.Tags == nil {
		return web.Invalid("tags", "tags is required")
	}
	saved, err := actions.TagSave(r, models.CurrentUser(r), atsession.From(r), repo(r), r.PathValue("rkey"), *form.Tags)
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "saved", saved)
	return web.Back()
}

func Destroy(r *web.Request) *web.Response {
	if err := actions.RemoveSave(r, models.CurrentUser(r), atsession.From(r), repo(r), r.PathValue("rkey")); err != nil {
		return web.Fail(err)
	}
	return web.Back()
}
