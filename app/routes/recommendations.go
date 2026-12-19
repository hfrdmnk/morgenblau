package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/recommendationfollows"
	"app/handlers/recommendations"
	"app/readers"
)

func recommendationPages(route *routing.Router, cfg *config.Config) {
	route.Get("/user/{did}/recommendations", recommendations.Show)
	route.Get("/user/{did}/avatar/{cid}", recommendations.Avatar)

	session := route.Middleware(readers.Authenticate{}, readers.HoldSession{})
	session.Post("/user/{did}/recommendations/follows", recommendationfollows.Store)
}

func publicRecommendations(route *routing.Router) {
	route.Get("/user/{did}/recommendations.opml", recommendations.OPML)
}
