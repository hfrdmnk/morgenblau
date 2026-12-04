package newsletteraddresses

import (
	"go.laravel.com/web"

	"app/models"
	"app/newsletters"
)

func Store(r *web.Request) *web.Response {
	if _, err := newsletters.ProvisionAddress(r, models.CurrentUser(r).ID); err != nil {
		return web.Fail(err)
	}
	return web.Back()
}
