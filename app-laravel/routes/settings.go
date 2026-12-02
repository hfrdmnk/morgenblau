package routes

import (
	"net/http"

	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/exports"
	"app/handlers/followinglists"
	"app/readers"
)

func settings(route *routing.Router, cfg *config.Config) {
	reader := route.Middleware(readers.Authenticate{})
	reader.Inertia("/settings", "Settings/General")
	reader.Inertia("/settings/general", "Settings/General")
	reader.Inertia("/settings/export", "Settings/Export")

	reader.Put("/settings/public-following", followinglists.Update)

	pdsReads := reader.Middleware(readers.HoldSession{})
	pdsReads.Get("/settings/export.opml", exports.Show)
}

func publicFollowing(route *routing.Router) {
	for _, format := range []string{followinglists.JSON, followinglists.OPML} {
		path := "/user/{did}/following." + format
		route.Handle("GET "+path, followinglists.Show(format))
		route.Handle("OPTIONS "+path, http.HandlerFunc(followinglists.Preflight))
	}
}
