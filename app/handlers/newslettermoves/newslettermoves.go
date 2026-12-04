package newslettermoves

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/newsletters"
)

type MoveMessage struct {
	SourceID       *string `json:"sourceId"`
	NewSourceTitle *string `json:"newSourceTitle"`
}

func (f *MoveMessage) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.SourceID, rule.When(f.NewSourceTitle == nil, rule.Required), rule.When(f.NewSourceTitle != nil, rule.Prohibited)),
	)
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[MoveMessage]()
	if err != nil {
		return web.Fail(err)
	}
	target := newsletters.MoveTarget{}
	if form.SourceID != nil {
		target.SourceID = *form.SourceID
	}
	if form.NewSourceTitle != nil {
		target.NewSourceTitle = *form.NewSourceTitle
	}
	if _, err := newsletters.MoveMessage(r, models.CurrentUser(r).ID, r.PathValue("id"), target); err != nil {
		return web.Fail(err)
	}
	return web.Back()
}
