package devlogins

import (
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/handlers/sessions"
	"app/readers"
	"app/services"
)

func Show(r *web.Request) *web.Response {
	if !sessions.DevLoginEnabled(r) {
		return web.Abort(http.StatusNotFound)
	}
	return web.JSON(map[string]bool{"enabled": true}).WithHeader("Cache-Control", "no-store")
}

func Store(r *web.Request) *web.Response {
	if !sessions.DevLoginEnabled(r) {
		return web.Abort(http.StatusNotFound)
	}
	svc := services.From(r)
	sess, err := svc.Sessions.LoginDev(r)
	if err != nil {
		return plain(http.StatusBadGateway, "Could not sign in to the development account. Check the server credentials and try again.\n")
	}
	if !svc.Allowlist.Allows(sess.Data.AccountDID) {
		return plain(http.StatusForbidden, "This account is not invited to the Morgenblau alpha.\n")
	}
	if err := readers.SignIn(r, sess.Data.AccountDID, sess.Data.SessionID); err != nil {
		return web.Fail(err)
	}
	if r.Header.Get("X-Inertia") != "" {
		return inertia.Location("/")
	}
	return web.NoContent().WithHeader("Cache-Control", "no-store")
}

func plain(status int, message string) *web.Response {
	return web.Text(message).WithStatus(status).WithHeader("Cache-Control", "no-store")
}
