package sessions

import (
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/models"
	"app/readers"
	"app/services"
)

type loginPage struct {
	Error  string `json:"error"`
	Handle string `json:"handle"`
}

func Create(r *web.Request) *web.Response {
	page, err := r.Query[loginPage]()
	if err != nil {
		return web.Fail(err)
	}
	var code any
	if page.Error != "" {
		code = page.Error
	}
	return inertia.Render("Auth/Login", inertia.Props{
		"error":           code,
		"handle":          page.Handle,
		"devLoginEnabled": DevLoginEnabled(r),
	})
}

func DevLoginEnabled(r *web.Request) bool {
	return config.From(r).App.Env == "local" && services.From(r).Sessions.DevEnabled()
}

type login struct {
	Handle string `json:"handle"`
}

func Store(r *web.Request) *web.Response {
	form, err := r.Bind[login]()
	if err != nil {
		return web.Text("invalid form\n").WithStatus(http.StatusBadRequest)
	}
	handle := strings.TrimSpace(form.Handle)
	if handle == "" {
		return web.Text("handle is required\n").WithStatus(http.StatusBadRequest)
	}
	authorize, err := services.From(r).SignIn.StartAuthFlow(r, handle)
	if err != nil {
		slog.WarnContext(r, "StartAuthFlow failed", "err", err)
		query := url.Values{"error": {"handle"}, "handle": {handle}}
		return web.Redirect("/login?" + query.Encode()).WithStatus(http.StatusSeeOther)
	}
	if r.Header.Get("X-Inertia") != "" {
		return inertia.Location(authorize)
	}
	return web.Redirect(authorize)
}

func Destroy(r *web.Request) *web.Response {
	if user := models.CurrentUser(r); user != nil {
		endPDSSession(r, user)
	}
	if err := auth.Logout(r); err != nil {
		return web.Fail(err)
	}
	inertia.ClearHistory(r)
	return web.Redirect("/login")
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
