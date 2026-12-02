package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/digestrefreshes"
	"app/readers"
)

func reading(route *routing.Router, cfg *config.Config) {
	route.Post("/digest/refresh", digestrefreshes.Store).Middleware(readers.Authenticate{})
}
