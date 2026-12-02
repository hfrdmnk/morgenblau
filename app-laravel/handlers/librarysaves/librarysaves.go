package librarysaves

import (
	"go.laravel.com/web"

	"app/handlers/library"
	"app/models"
)

func Index(r *web.Request) *web.Response {
	saves, err := library.Saves(r, models.CurrentUser(r).ID)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(saves).WithHeader("Cache-Control", "private, no-store")
}
