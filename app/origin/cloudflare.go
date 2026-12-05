package origin

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/web"

	"app/services"
)

const Header = "X-Morgenblau-Origin-Secret"

func Guarded(env config.Environment) bool {
	return env != config.Local && env != config.Testing
}

type Cloudflare struct{}

func (Cloudflare) Handle(r *web.Request, next web.Next) *web.Response {
	want := []byte(services.From(r).OriginSecret)
	if isFlyHealthCheckOrACMEChallenge(r.Request) || len(want) > 0 && subtle.ConstantTimeCompare([]byte(r.Header.Get(Header)), want) == 1 {
		return next(r)
	}
	return web.NoContent().WithStatus(http.StatusForbidden)
}

func isFlyHealthCheckOrACMEChallenge(r *http.Request) bool {
	return r.Method == http.MethodGet && r.URL.Path == "/api/health" || strings.HasPrefix(r.URL.Path, "/.well-known/acme-challenge/")
}
