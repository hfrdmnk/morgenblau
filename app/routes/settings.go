package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/exports"
	"app/handlers/feedback"
	"app/handlers/followinglists"
	"app/handlers/generalsettings"
	"app/handlers/importgrants"
	"app/handlers/importplans"
	"app/handlers/imports"
	"app/handlers/privatestorage"
	"app/readers"
)

const feedbackBodyLimit = 13 << 20

func settings(route *routing.Router, cfg *config.Config) {
	reader := route.Middleware(readers.Authenticate{})
	reader.Get("/settings", generalsettings.Show)
	reader.Get("/settings/general", generalsettings.Show)
	reader.Inertia("/settings/export", "Settings/Export")
	reader.Get("/settings/import", imports.Show)

	reader.Put("/settings/public-following", followinglists.Update)
	reader.Post("/feedback", feedback.Store).Limits(web.Limits{Body: feedbackBodyLimit, Uploads: feedbackBodyLimit})

	session := reader.Middleware(readers.HoldSession{})
	session.JSON().Get("/settings/export.opml", exports.Show)
	session.Post("/sources/import/prepare", importplans.Store)
	session.Post("/sources/import", imports.Store)
	session.Post("/sources/import/private", importgrants.Store)
	session.Get("/sources/import/private", importgrants.Show)
	session.Post("/settings/private-storage", privatestorage.Store)
}

func publicFollowing(route *routing.Router) {
	for _, format := range []string{followinglists.JSON, followinglists.OPML} {
		path := "/user/{did}/following." + format
		route.Get(path, followinglists.Show(format))
	}
}
