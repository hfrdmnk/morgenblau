package oauthcallbacks

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/bluesky-social/indigo/atproto/auth/oauth"
	"go.laravel.com/web"

	"app/handlers/importgrants"
	"app/readers"
	"app/services"
)

func Show(r *web.Request) *web.Response {
	if importgrants.Returning(r) {
		return web.Redirect("/sources/import/private?" + r.URL.RawQuery).WithStatus(http.StatusSeeOther)
	}
	svc := services.From(r)
	sess, err := svc.SignIn.ProcessCallback(r, r.URL.Query())
	if err != nil {
		if callbackErr, ok := errors.AsType[*oauth.AuthRequestCallbackError](err); ok {
			slog.WarnContext(r, "authorization server returned error", "code", callbackErr.ErrorCode, "desc", callbackErr.ErrorDescription)
		} else {
			slog.WarnContext(r, "ProcessCallback failed", "err", err)
		}
		return web.RedirectRoute("login").WithQuery(url.Values{"error": {"callback"}}).WithStatus(http.StatusSeeOther)
	}
	if !svc.Allowlist.Allows(sess.AccountDID) {
		if err := svc.SignIn.Logout(r, sess.AccountDID, sess.SessionID); err != nil {
			slog.WarnContext(r, "denied alpha session cleanup failed", "err", err)
		}
		slog.InfoContext(r, "alpha sign-in denied", "did", sess.AccountDID)
		return web.RedirectRoute("login").WithQuery(url.Values{"error": {"alpha"}}).WithStatus(http.StatusSeeOther)
	}
	if err := readers.SignIn(r, sess.AccountDID, sess.SessionID); err != nil {
		return web.Fail(err)
	}
	return web.Redirect(readers.Landing(r))
}
