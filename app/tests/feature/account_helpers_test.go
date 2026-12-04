package feature_test

import (
	"context"
	"io"
	"net/url"
	"testing"

	"github.com/bluesky-social/indigo/atproto/auth/oauth"
	"github.com/bluesky-social/indigo/atproto/syntax"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/atsession"
	"app/database/factories"
	"app/models"
	"app/readers"
	"app/services"
	"app/tests"
)

type fakeSignIn struct {
	authorize   string
	startErr    error
	startedWith string

	session     *oauth.ClientSessionData
	callbackErr error

	loggedOut []string
}

func (f *fakeSignIn) StartAuthFlow(_ context.Context, identifier string) (string, error) {
	f.startedWith = identifier
	return f.authorize, f.startErr
}

func (f *fakeSignIn) ProcessCallback(context.Context, url.Values) (*oauth.ClientSessionData, error) {
	return f.session, f.callbackErr
}

func (f *fakeSignIn) Logout(_ context.Context, did syntax.DID, sid string) error {
	f.loggedOut = append(f.loggedOut, did.String()+"|"+sid)
	return nil
}

func installSignIn(client *laraveltest.Client, signIn *fakeSignIn) {
	services.From(client.Context()).SignIn = signIn
}

func signInThroughCallback(t *testing.T, client *laraveltest.Client) (models.User, *tests.PDS) {
	t.Helper()
	user := client.Create(factories.User)
	pds := tests.NewPDS(t)
	pds.Install(client)
	pds.AddAccount(syntax.DID(user.DID), *user.Handle)
	sessionID := pds.OAuthSession(t, client, user)
	installSignIn(client, &fakeSignIn{session: &oauth.ClientSessionData{AccountDID: syntax.DID(user.DID), SessionID: sessionID}})
	client.WithoutRedirects().Get("/oauth/callback?state=s&code=c").AssertRedirect("/").AssertAuthenticatedAs(&user)
	return user, pds
}

func withProbeRoutes() laraveltest.Option {
	return laraveltest.OptionFunc(func(t testing.TB, options *laravel.Options) {
		web := options.Routes.Web
		options.Routes.Web = func(route *routing.Router, cfg *config.Config) {
			probes(route)
			web(route, cfg)
		}
	})
}

func probes(route *routing.Router) {
	route.Get("/__probe/page", func(r *web.Request) *web.Response {
		return inertia.Render("Error", inertia.Props{"status": 200})
	})
	reader := route.Middleware(readers.Authenticate{})
	reader.Get("/__probe/reader", probeReader)
	reader.Get("/api/probe", probeReader)
	reader.Post("/api/probe/body", probeBody)
	reader.Post("/api/feedback-probe", probeBody).Middleware(readers.FeedbackBodyLimit)
	reader.Post("/api/probe/write", probeWrite).Middleware(readers.HoldSession{})
	reader.Get("/api/probe/write", probeWrite)
	admin := route.Middleware(readers.Admin{})
	admin.Get("/admin/probe", probeAdmin)
	admin.Get("/api/admin/probe", probeAdmin)
}

func probeReader(r *web.Request) *web.Response {
	return web.JSON(map[string]string{"did": atsession.From(r).Data.AccountDID.String()})
}

func probeBody(r *web.Request) *web.Response {
	if _, err := io.ReadAll(r.Body); err != nil {
		return web.Fail(err)
	}
	return web.NoContent()
}

func probeWrite(*web.Request) *web.Response {
	return web.NoContent()
}

func probeAdmin(r *web.Request) *web.Response {
	return web.JSON(map[string]bool{"admin": readers.IsAdmin(r)})
}
