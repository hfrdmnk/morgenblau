package devlogins

import (
	"log/slog"
	"net/http"
	"net/url"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/readers"
	"app/services"
)

func Show(r *web.Request) *web.Response {
	if !readers.DevLoginEnabled(r) {
		return web.Abort(http.StatusNotFound)
	}
	return web.JSON(map[string]bool{"enabled": true}).WithHeader("Cache-Control", "no-store")
}

func Store(r *web.Request) *web.Response {
	if !readers.DevLoginEnabled(r) {
		return web.Abort(http.StatusNotFound)
	}
	svc := services.From(r)
	sess, err := svc.Sessions.LoginDev(r)
	if err != nil {
		return web.Abortf(http.StatusBadGateway, "Could not sign in to the development account. Check the server credentials and try again.").WithHeader("Cache-Control", "no-store")
	}
	if !svc.Allowlist.Allows(sess.Data.AccountDID) {
		slog.InfoContext(r, "alpha sign-in denied", "did", sess.Data.AccountDID)
		return web.RedirectRoute("login").WithQuery(url.Values{"error": {"alpha"}}).WithStatus(http.StatusSeeOther).WithHeader("Cache-Control", "no-store")
	}
	if err := readers.SignIn(r, sess.Data.AccountDID, sess.Data.SessionID); err != nil {
		return web.Fail(err)
	}
	if r.Header.Get("X-Inertia") != "" {
		return inertia.Location(readers.Landing(r))
	}
	return web.NoContent().WithHeader("Cache-Control", "no-store")
}
