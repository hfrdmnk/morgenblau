package routes

import (
	"net/http"

	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

const bodyLimit = 1 << 20

func Web(route *routing.Router, cfg *config.Config) {
	route = route.Limits(web.Limits{Body: bodyLimit, Uploads: bodyLimit})
	account(route, cfg)
	reading(route, cfg)
	sources(route, cfg)
	saves(route, cfg)
	newsletters(route, cfg)
	webSources(route, cfg)
	settings(route, cfg)
	admin(route, cfg)
	public(route, cfg)
	recommendationPages(route, cfg)

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
