package newslettersaves

import (
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/newsletters"
)

type StoreSave struct {
	MessageID string `json:"messageId"`
}

func (f *StoreSave) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.MessageID, rule.Required))
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreSave]()
	if err != nil {
		return web.Fail(err)
	}
	id, err := newsletters.SaveMessage(r, models.CurrentUser(r).ID, form.MessageID)
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "newsletterSaveId", id)
	return web.Back()
}

type UpdateTags struct {
	Tags *[]string `json:"tags"`
}

func (f *UpdateTags) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Tags, rule.Present, rule.Max(newsletters.MaxSaveTags), rule.Each(rule.Required, rule.Max(newsletters.MaxTagLength))),
	)
}

func Update(r *web.Request) *web.Response {
	form, err := r.Validate[UpdateTags]()
	if err != nil {
		return web.Fail(err)
	}
	if form.Tags == nil {
		return web.Invalid("tags", "The tags field must be present.")
	}
	if _, err := newsletters.SetSaveTags(r, models.CurrentUser(r).ID, r.PathValue("id"), *form.Tags); err != nil {
		return web.Fail(err)
	}
	return web.Back()
}

func Destroy(r *web.Request) *web.Response {
	if err := newsletters.DeleteSave(r, models.CurrentUser(r).ID, r.PathValue("id")); err != nil {
		return web.Fail(err)
	}
	return web.Back()
}
