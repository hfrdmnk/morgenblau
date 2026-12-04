package siteprofiles

import (
	"go.laravel.com/web"

	"app/actions"
	"app/models"
)

type lookup struct {
	URL string `json:"url"`
}

func Show(r *web.Request) *web.Response {
	query, err := r.Query[lookup]()
	if err != nil {
		return web.Fail(err)
	}
	profile, err := actions.Profile(r, models.CurrentUser(r).ID, query.URL)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]*actions.SiteProfile{"profile": profile})
}
