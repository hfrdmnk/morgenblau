package newsletterstops

import (
	"go.laravel.com/web"

	"app/models"
	"app/newsletters"
)

func Store(r *web.Request) *web.Response {
	if _, err := newsletters.StopSource(r, models.CurrentUser(r).ID, r.PathValue("id")); err != nil {
		return web.Fail(err)
	}
	return web.Back()
}

func Destroy(r *web.Request) *web.Response {
	if _, err := newsletters.EnableSource(r, models.CurrentUser(r).ID, r.PathValue("id")); err != nil {
		return web.Fail(err)
	}
	return web.Back()
}
