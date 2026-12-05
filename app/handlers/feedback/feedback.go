package feedback

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
)

type submission struct {
	Message string        `json:"message"`
	Context string        `json:"context"`
	Images  []*web.Upload `json:"images"`
}

const maxImages = 5

var imageTypes = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}

func (f *submission) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Message, rule.Required.Message("Write a message.")),
		rule.Field(&f.Images,
			rule.Max(maxImages).Message("Attach up to :max images."),
			rule.Each(rule.Mimes(imageTypes...).Message("Attach images as PNG, JPEG, GIF or WebP.")),
		),
	)
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[submission]()
	if err != nil {
		return web.Fail(err)
	}
	err = actions.SendFeedback(r, models.CurrentUser(r), actions.Feedback{
		Message:   form.Message,
		Context:   form.Context,
		Images:    form.Images,
		UserAgent: r.UserAgent(),
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.Back()
}
