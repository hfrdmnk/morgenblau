package feedback

import (
	"go.laravel.com/web"

	"app/actions"
	"app/models"
)

type submission struct {
	Message string        `json:"message"`
	Context string        `json:"context"`
	Images  []*web.Upload `json:"images"`
}

func Store(r *web.Request) *web.Response {
	form, err := r.Bind[submission]()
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
