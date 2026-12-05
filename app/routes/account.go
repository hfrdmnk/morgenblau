package routes

import (
	"net/http"

	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/devlogins"
	"app/handlers/oauthcallbacks"
	"app/handlers/sessions"
	"app/readers"
)

const signInRequestsPerClientMinute = 10

var devLoginOrigin = http.NewCrossOriginProtection()

func account(route *routing.Router, cfg *config.Config) {
	signIn := middleware.ThrottlePerMinute(signInRequestsPerClientMinute).WithBucket("sign-in")

	route.Get("/login", sessions.Create).Name("login").Middleware(readers.Guest{})
	route.Post("/oauth/login", sessions.Store).Middleware(signIn).Without(middleware.ValidateCSRFToken{})
	route.Get("/oauth/callback", oauthcallbacks.Show).Middleware(signIn)
	route.Post("/oauth/logout", sessions.Destroy)

	if cfg.App.Env == "local" {
		devLogin := route.Without(middleware.ValidateCSRFToken{}).Middleware(web.WrapMiddleware(devLoginOrigin.Handler))
		devLogin.Get("/__dev/login", devlogins.Show)
		devLogin.Post("/__dev/login", devlogins.Store)
	}
}
