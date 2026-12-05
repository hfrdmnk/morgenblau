package routes

import (
	"net/http"

	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/exports"
	"app/handlers/feedback"
	"app/handlers/followinglists"
	"app/handlers/importplans"
	"app/handlers/imports"
	"app/readers"
)

const feedbackBodyLimit = 13 << 20

func settings(route *routing.Router, cfg *config.Config) {
	reader := route.Middleware(readers.Authenticate{})
	reader.Inertia("/settings", "Settings/General")
	reader.Inertia("/settings/general", "Settings/General")
	reader.Inertia("/settings/export", "Settings/Export")
	reader.Get("/settings/import", imports.Show)

	reader.Put("/settings/public-following", followinglists.Update)
	reader.Post("/feedback", feedback.Store).Limits(web.Limits{Body: feedbackBodyLimit, Uploads: feedbackBodyLimit})

	session := reader.Middleware(readers.HoldSession{})
	session.Get("/settings/export.opml", exports.Show)
	session.Post("/sources/import/prepare", importplans.Store)
	session.Post("/sources/import", imports.Store)
}

func publicFollowing(route *routing.Router) {
	for _, format := range []string{followinglists.JSON, followinglists.OPML} {
		path := "/user/{did}/following." + format
		route.Handle("GET "+path, followinglists.Show(format))
		route.Handle("OPTIONS "+path, http.HandlerFunc(followinglists.Preflight))
	}
}
