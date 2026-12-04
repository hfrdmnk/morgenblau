package origin

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"go.laravel.com/config"
)

const Header = "X-Morgenblau-Origin-Secret"

func Guarded(env config.Environment) bool {
	return env != config.Local && env != config.Testing
}

func Cloudflare(secret string) func(http.Handler) http.Handler {
	want := []byte(strings.TrimSpace(secret))
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isFlyHealthCheckOrACMEChallenge(r) || len(want) > 0 && subtle.ConstantTimeCompare([]byte(r.Header.Get(Header)), want) == 1 {
				next.ServeHTTP(w, r)
				return
			}
			w.WriteHeader(http.StatusForbidden)
		})
	}
}

func isFlyHealthCheckOrACMEChallenge(r *http.Request) bool {
	return r.Method == http.MethodGet && r.URL.Path == "/api/health" || strings.HasPrefix(r.URL.Path, "/.well-known/acme-challenge/")
}
