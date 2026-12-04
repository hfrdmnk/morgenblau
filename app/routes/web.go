package routes

import (
	"net/http"

	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

func Web(route *routing.Router, cfg *config.Config) {
	account(route, cfg)
	reading(route, cfg)
	sources(route, cfg)
	saves(route, cfg)
	newsletters(route, cfg)
	webSources(route, cfg)
	settings(route, cfg)
	admin(route, cfg)
	public(route, cfg)

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
