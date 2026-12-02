package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/usage"
	"app/readers"
)

func admin(route *routing.Router, cfg *config.Config) {
	route.Middleware(readers.Admin{}).Get("/admin", usage.Index)
}
