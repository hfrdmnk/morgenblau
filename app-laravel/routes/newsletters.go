package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/newsletteraddresses"
	"app/handlers/newsletterassets"
	"app/handlers/newsletterimages"
	"app/handlers/newslettermoves"
	"app/handlers/newsletteropens"
	"app/handlers/newslettersaves"
	"app/handlers/newslettersources"
	"app/handlers/newsletterstops"
	"app/handlers/newsletterunsubscribes"
	"app/readers"
)

func newsletters(route *routing.Router, cfg *config.Config) {
	reader := route.Middleware(readers.Authenticate{})

	reader.Post("/newsletters/address", newsletteraddresses.Store)

	reader.JSON().Get("/sources/newsletters", newslettersources.Index)
	reader.Get("/sources/newsletters/{id}", newslettersources.Show)
	reader.Patch("/sources/newsletters/{id}", newslettersources.Update)
	reader.Delete("/sources/newsletters/{id}", newslettersources.Destroy)
	reader.Post("/sources/newsletters/{id}/stop", newsletterstops.Store)
	reader.Delete("/sources/newsletters/{id}/stop", newsletterstops.Destroy)
	reader.Post("/sources/newsletters/{id}/unsubscribe", newsletterunsubscribes.Store)

	reader.Post("/newsletters/messages/{id}/images", newsletterimages.Store)
	reader.Post("/newsletters/messages/{id}/move", newslettermoves.Store)
	reader.Post("/newsletters/messages/{id}/open", newsletteropens.Store)

	reader.Post("/newsletter-saves", newslettersaves.Store)
	reader.Patch("/newsletter-saves/{id}", newslettersaves.Update)
	reader.Delete("/newsletter-saves/{id}", newslettersaves.Destroy)

	reader.Get("/api/newsletter-assets/{token}", newsletterassets.Show)
}
