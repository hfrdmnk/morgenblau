package sourcefeeds

import (
	"go.laravel.com/web"

	"app/actions"
	"app/models"
)

func Index(r *web.Request) *web.Response {
	sources, err := actions.Sources(r, models.CurrentUser(r).ID)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(sources)
}
