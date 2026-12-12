package readers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/bluesky-social/indigo/atproto/syntax"
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/web"

	"app/atsession"
	"app/events"
	"app/models"
	"app/oauth/store"
	"app/services"
)

const SessionKey = "atproto_session_id"

func SignIn(r *web.Request, did syntax.DID, sessionID string) error {
	user, err := store.Reader(r, did)
	if err != nil {
		return err
	}
	if err := auth.Login(r, &user, false); err != nil {
		return err
	}
	r.Session().Put(SessionKey, sessionID)
	if err := event.Dispatch(r, events.ReaderSignedIn{UserID: user.ID}); err != nil {
		laravel.Report(r, err)
	}
	return nil
}

func SessionID(r *web.Request) string {
	sessionID, _ := r.Session().Value[string](SessionKey)
	return sessionID
}

func DevLoginEnabled(r *web.Request) bool {
	return config.From(r).App.Env == "local" && services.From(r).Sessions.DevEnabled()
}

type Resume struct{}

func (Resume) Handle(r *web.Request, next web.Next) *web.Response {
	sess, err := resume(r)
	if err != nil {
		return web.Fail(err)
	}
	if sess == nil {
		return next(r)
	}
	r = r.WithContext(atsession.With(r.Context(), sess))
	res := next(r)
	if isFullPageLoad(r) && res.Status >= 200 && res.Status < 300 {
		if err := event.Dispatch(r, events.ReaderEntered{UserID: models.CurrentUser(r).ID}); err != nil {
			laravel.Report(r, err)
		}
	}
	return res
}

func resume(r *web.Request) (*atsession.Session, error) {
	user := models.CurrentUser(r)
	if user == nil {
		return nil, nil
	}
	svc := services.From(r)
	sessionID := SessionID(r)
	did, err := syntax.ParseDID(user.DID)
	if sessionID == "" || err != nil || !svc.Allowlist.Allows(did) {
		return nil, auth.Logout(r)
	}
	sess, err := svc.Sessions.ResumeSession(r, did, sessionID)
	switch {
	case err == nil:
		return sess, nil
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		slog.DebugContext(r, "resume session transient", "err", err)
		return nil, nil
	default:
		slog.InfoContext(r, "resume session failed, signing the reader out", "did", did, "err", err)
		return nil, auth.Logout(r)
	}
}

func isFullPageLoad(r *web.Request) bool {
	if r.Method != http.MethodGet || r.Header.Get("X-Inertia") != "" {
		return false
	}
	if dest := r.Header.Get("Sec-Fetch-Dest"); dest != "" {
		return dest == "document"
	}
	return strings.Contains(r.Header.Get("Accept"), "text/html")
}

type Authenticate struct{}

func (Authenticate) Handle(r *web.Request, next web.Next) *web.Response {
	if atsession.From(r) == nil {
		return refuseGuest(r)
	}
	return next(r)
}

type Guest struct{}

func (Guest) Handle(r *web.Request, next web.Next) *web.Response {
	if atsession.From(r) != nil {
		return web.RedirectRoute("digest")
	}
	return next(r)
}

type Admin struct{}

func (Admin) Handle(r *web.Request, next web.Next) *web.Response {
	if atsession.From(r) == nil {
		return refuseGuest(r)
	}
	if err := auth.Authorize(r, ViewAdmin()); err != nil {
		if isAPI(r) {
			return web.JSON(errorBody{Code: "not_found", Message: "not found"}).WithStatus(http.StatusNotFound)
		}
		return web.Fail(err)
	}
	return next(r.WithContext(context.WithValue(r.Context(), adminKey{}, true)))
}

func ViewAdmin() auth.Ability[models.User] {
	return func(ctx context.Context, user *models.User) error {
		if !services.From(ctx).Admins.Includes(syntax.DID(user.DID)) {
			return auth.DenyAsNotFound()
		}
		return nil
	}
}

type adminKey struct{}

func IsAdmin(ctx context.Context) bool {
	admin, _ := ctx.Value(adminKey{}).(bool)
	return admin
}

type HoldSession struct{}

func (HoldSession) Handle(r *web.Request, next web.Next) *web.Response {
	sess := atsession.From(r)
	if sess == nil {
		return next(r)
	}
	svc := services.From(r)
	unlock, err := svc.SessionStore.LockSession(r, sess.Data.AccountDID, sess.Data.SessionID)
	if err != nil {
		return web.Fail(err)
	}
	defer unlock()
	fresh, err := svc.Sessions.ResumeSession(r, sess.Data.AccountDID, sess.Data.SessionID)
	if err != nil {
		return web.Fail(err)
	}
	return next(r.WithContext(atsession.With(r.Context(), fresh)))
}

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func refuseGuest(r *web.Request) *web.Response {
	if isAPI(r) {
		return web.JSON(errorBody{Code: "unauthenticated", Message: "Your session ended. Sign in again."}).WithStatus(http.StatusUnauthorized)
	}
	return web.RedirectRoute("login")
}

func isAPI(r *web.Request) bool {
	return strings.HasPrefix(r.URL.Path, "/api/") || r.Route().JSON
}

func ResumeStoredSession(ctx context.Context, user models.User) (*atsession.Session, error) {
	did, err := syntax.ParseDID(user.DID)
	if err != nil {
		return nil, err
	}
	sessionID, err := db.Table("oauth_sessions").
		WhereEq("user_id", user.ID).
		OrderByDesc("updated_at").
		OrderByDesc("id").
		Value[string](ctx, "session_id")
	if err != nil {
		return nil, err
	}
	svc := services.From(ctx)
	unlock, err := svc.SessionStore.LockSession(ctx, did, sessionID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	sess, err := svc.Sessions.ResumeSession(ctx, did, sessionID)
	if err != nil {
		return nil, err
	}
	if err := sess.RefreshTokens(ctx); err != nil {
		slog.WarnContext(ctx, "stored session: eager token refresh failed", "user", user.ID, "err", err)
	}
	return sess, nil
}
