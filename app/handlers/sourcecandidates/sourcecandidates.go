package sourcecandidates

import (
	"go.laravel.com/web"

	"app/actions"
	"app/models"
)

type lookup struct {
	URL string `json:"url"`
}

func Index(r *web.Request) *web.Response {
	query, err := r.Query[lookup]()
	if err != nil {
		return web.Fail(err)
	}
	discovery, err := actions.Discover(r, models.CurrentUser(r).ID, query.URL)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(discovery)
}
