package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/about"
)

func public(route *routing.Router, cfg *config.Config) {
	route.Get("/about", about.Show)

	if cfg.App.Env == "local" {
		route.Inertia("/__dev/styleguide", "Dev/Styleguide")
	}
}
