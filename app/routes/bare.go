package routes

import (
	"time"

	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/newsletterwebhooks"
	"app/handlers/oauthclient"
)

func Bare(route *routing.Router, cfg *config.Config) {
	route.Get("/oauth-client-metadata.json", oauthclient.Metadata)
	route.Get("/oauth-import-client-metadata.json", oauthclient.ImportMetadata)
	route.Get("/oauth-jwks.json", oauthclient.JWKS)
	webSourceFeeds(route)
	publicFollowing(route)
	publicRecommendations(route)
	route.Handle("POST /webhooks/postshiba", newsletterwebhooks.PostShiba).Limits(web.Limits{Body: web.NoLimit, Uploads: web.NoLimit}).Timeout(2 * time.Minute)
}
