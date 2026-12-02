package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/health"
	"app/handlers/oauthclient"
)

func Bare(route *routing.Router, cfg *config.Config) {
	route.Get("/api/health", health.Show)
	route.Get("/oauth-client-metadata.json", oauthclient.Metadata)
	route.Get("/oauth-jwks.json", oauthclient.JWKS)
	webSourceFeeds(route)
}
