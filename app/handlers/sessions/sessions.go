package sessions

import (
	"log/slog"

	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/readers"
	"app/services"
)

type loginPage struct {
	Error  string `json:"error"`
	Handle string `json:"handle"`
	Return string `json:"return"`
}

func Create(r *web.Request) *web.Response {
	page, err := r.Query[loginPage]()
	if err != nil {
		return web.Fail(err)
	}
	readers.RememberLanding(r, page.Return)
	var code any
	if page.Error != "" {
		code = page.Error
	}
	return inertia.Render("Auth/Login", inertia.Props{
		"error":           code,
		"handle":          page.Handle,
		"devLoginEnabled": readers.DevLoginEnabled(r),
	})
}

type login struct {
	Handle string `json:"handle"`
}

func (f *login) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Handle, rule.Required))
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[login]()
	if err != nil {
		return web.Fail(err)
	}
	authorize, err := services.From(r).SignIn.StartAuthFlow(r, form.Handle)
	if err != nil {
		slog.WarnContext(r, "StartAuthFlow failed", "err", err)
		return web.Invalid("handle", "Couldn’t start sign-in with that handle. Check the spelling and try again.")
	}
	return inertia.Location(authorize)
}

func Destroy(r *web.Request) *web.Response {
	if user := models.CurrentUser(r); user != nil {
		endPDSSession(r, user)
	}
	if err := auth.Logout(r); err != nil {
		return web.Fail(err)
	}
	inertia.ClearHistory(r)
	return web.RedirectRoute("login")
}

func endPDSSession(r *web.Request, user *models.User) {
	sessionID := readers.SessionID(r)
	did, err := syntax.ParseDID(user.DID)
	if sessionID == "" || err != nil {
		return
	}
	svc := services.From(r)
	unlock, err := svc.SessionStore.LockSession(r, did, sessionID)
	if err != nil {
		slog.WarnContext(r, "logout without the session lock", "err", err)
	} else {
		defer unlock()
	}
	if err := svc.Sessions.Logout(r, did, sessionID); err != nil {
		slog.WarnContext(r, "Logout failed (signed out anyway)", "err", err)
	}
}
