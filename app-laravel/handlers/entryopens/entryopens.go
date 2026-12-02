package entryopens

import (
	"net/http"

	"go.laravel.com/web"

	"app/actions"
	"app/models"
)

func Store(r *web.Request) *web.Response {
	opened, err := actions.MarkPostOpened(r, models.CurrentUser(r).ID, r.PathValue("slug"))
	if err != nil {
		return web.Fail(err)
	}
	if !opened {
		return web.Abort(http.StatusNotFound)
	}
	return web.NoContent()
}
