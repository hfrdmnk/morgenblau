package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/avatars"
	"app/handlers/bodyimages"
	"app/handlers/catchups"
	"app/handlers/digestrefreshes"
	"app/handlers/digests"
	"app/handlers/entries"
	"app/handlers/entrylists"
	"app/handlers/entryopens"
	"app/handlers/extractions"
	"app/handlers/favicons"
	"app/handlers/previewimages"
	"app/handlers/transcripts"
	"app/readers"
)

func reading(route *routing.Router, cfg *config.Config) {
	reader := route.Middleware(readers.Authenticate{})
	reader.Get("/", digests.Index).Name("digest")
	reader.Get("/catchup", catchups.Index).Name("catchup")
	reader.Get("/entry/{slug}", entries.Show).Name("entries.show")
	reader.Post("/entry/{slug}/extract", extractions.Store)
	reader.Post("/digest/refresh", digestrefreshes.Store)

	lookup := reader.JSON()
	lookup.Get("/entries", entrylists.Index)
	lookup.Post("/entry/{slug}/open", entryopens.Store)
	lookup.Post("/entry/{slug}/transcript", transcripts.Store)
	lookup.Get("/api/entries/{slug}/image", previewimages.Show)
	lookup.Get("/api/entries/{slug}/images", bodyimages.Show)
	lookup.Get("/api/favicon", favicons.Show)
	lookup.Get("/api/avatars/{did}/{cid}", avatars.Show)
}
