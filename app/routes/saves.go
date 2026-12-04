package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/library"
	"app/handlers/librarysaves"
	savepages "app/handlers/saves"
	"app/handlers/savetags"
	"app/pds"
	"app/readers"
)

func saves(route *routing.Router, cfg *config.Config) {
	reader := route.Middleware(readers.Authenticate{})
	reader.Get("/library", library.Index).Name("library.index")

	lookup := reader.JSON()
	lookup.Get("/saves", librarysaves.Index)
	lookup.Get("/saves/tags", savetags.Index)

	commit := reader.Middleware(readers.HoldSession{}, pds.OneCommitPerRequest{})
	commit.Post("/saves", savepages.Store).Name("saves.store")
	commit.Patch("/saves/{rkey}", savepages.Update).Name("saves.update")
	commit.Delete("/saves/{rkey}", savepages.Destroy).Name("saves.destroy")
}
