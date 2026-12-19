package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/articlepreviews"
	"app/handlers/recommendations"
	"app/handlers/siteprofiles"
	"app/handlers/sourcecandidates"
	"app/handlers/sourcefeeds"
	"app/handlers/sourcepreviews"
	sourcepages "app/handlers/sources"
	"app/handlers/sourcetags"
	"app/handlers/subscriptions"
	"app/pds"
	"app/readers"
)

func sources(route *routing.Router, cfg *config.Config) {
	reader := route.Middleware(readers.Authenticate{})
	reader.Get("/sources", sourcepages.Index).Name("sources.index")
	reader.Get("/sources/{rkey}", sourcepages.Show).Name("sources.show")

	lookup := reader.JSON()
	lookup.Get("/sources/feeds", sourcefeeds.Index)
	lookup.Get("/sources/tags", sourcetags.Index)
	lookup.Get("/sources/candidates", sourcecandidates.Index)
	lookup.Get("/sources/previews", sourcepreviews.Index)
	lookup.Get("/sources/previews/article", articlepreviews.Show)
	lookup.Get("/sources/profile", siteprofiles.Show)

	commit := reader.Middleware(readers.HoldSession{}, pds.OneCommitPerRequest{})
	commit.Post("/sources", subscriptions.Store).Name("subscriptions.store")
	commit.Put("/sources/recommendations", recommendations.Update)
	commit.Patch("/sources/{rkey}", subscriptions.Update).Name("subscriptions.update")
	commit.Delete("/sources/{rkey}", subscriptions.Destroy).Name("subscriptions.destroy")
}
