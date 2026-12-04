package routes

import (
	"net/http"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/websources"
	"app/readers"
	"app/websource"
)

const generationRouteGrace = 10 * time.Second

func webSources(route *routing.Router, cfg *config.Config) {
	route.Middleware(readers.Authenticate{}).
		Post("/web-sources", websources.Store).
		Name("web-sources.store").
		Timeout(websource.SetupTimeout + generationRouteGrace)
}

func webSourceFeeds(route *routing.Router) {
	for _, path := range websource.FeedPaths {
		route.Handle("GET "+path+"{id}", http.HandlerFunc(websources.Feed))
	}
}
