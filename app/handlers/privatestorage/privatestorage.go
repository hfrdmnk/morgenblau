package privatestorage

import (
	"go.laravel.com/web"

	"app/actions"
	"app/atsession"
	"app/models"
)

func Store(r *web.Request) *web.Response {
	if _, err := actions.StartMove(r, models.CurrentUser(r), atsession.From(r)); err != nil {
		return web.Fail(err)
	}
	return web.Back()
}
