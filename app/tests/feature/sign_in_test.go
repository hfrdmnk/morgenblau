package feature_test

import (
	"context"
	"errors"
	"net/url"
	"testing"
	"time"

	"github.com/bluesky-social/indigo/atproto/auth/oauth"
	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/db"
	"go.laravel.com/eventtest"
	"go.laravel.com/laraveltest"

	"app/access"
	"app/atsession"
	"app/events"
	"app/oauth/store"
	"app/services"
	"app/tests"
)

func TestTheLoginPageShowsTheErrorAndHandleItWasSentBackWith(t *testing.T) {
	client := tests.New(t)

	client.Get("/login").AssertOK().AssertInertia("Auth/Login").
		AssertProp("error", nil).AssertProp("handle", "").AssertProp("devLoginEnabled", false)
	client.Get("/login?error=handle&handle=someone%26else.example").AssertOK().
		AssertProp("error", "handle").AssertProp("handle", "someone&else.example")
}

func TestSignInStartsTheFlowAtTheHandlesAuthorizationServer(t *testing.T) {
	client := tests.New(t)
	signIn := &fakeSignIn{authorize: "https://service.example.com/oauth/authorize?request_uri=urn:example"}
	installSignIn(client, signIn)

	client.WithoutRedirects().Post("/oauth/login", url.Values{"handle": {"user.example.com"}}).
		AssertFound().AssertHeader("Location", signIn.authorize)
	if signIn.startedWith != "user.example.com" {
		t.Errorf("StartAuthFlow called with %q", signIn.startedWith)
	}

	client.WithoutRedirects().WithHeader("X-Inertia", "true").Post("/oauth/login", url.Values{"handle": {"user.example.com"}}).
		AssertConflict().AssertHeader("X-Inertia-Location", signIn.authorize)
}

func TestSignInWithoutAHandleIsInvalid(t *testing.T) {
	client := tests.New(t)
	installSignIn(client, &fakeSignIn{})

	client.WithoutRedirects().From("/login").Post("/oauth/login", url.Values{"handle": {"  "}}).
		AssertRedirect("/login").AssertInvalidMessage("handle", "The handle field is required.")
}

func TestAHandleThatCannotStartSignInGoesBackToTheLoginPage(t *testing.T) {
	client := tests.New(t)
	signIn := &fakeSignIn{startErr: errors.New("bad handle")}
	installSignIn(client, signIn)

	client.WithoutRedirects().From("/login").Post("/oauth/login", url.Values{"handle": {" someone&else.example "}}).
		AssertFound().AssertRedirect("/login").
		AssertInvalidMessage("handle", "Couldn’t start sign-in with that handle. Check the spelling and try again.").
		AssertSessionHasInput("handle", "someone&else.example")
	if signIn.startedWith != "someone&else.example" {
		t.Errorf("StartAuthFlow called with %q", signIn.startedWith)
	}
}

func TestSignInPostsNeedNoCSRFTokenLikeTheVerifyHarnessSends(t *testing.T) {
	client := tests.New(t)
	installSignIn(client, &fakeSignIn{authorize: "https://service.example.com/oauth/authorize"})

	client.WithoutRedirects().WithHeader("Sec-Fetch-Site", "").Post("/oauth/login", url.Values{"handle": {"user.example.com"}}).AssertFound()
}

func TestTheCallbackSignsTheReaderInAndAnnouncesIt(t *testing.T) {
	client := tests.New(t)
	dispatched := eventtest.New(client, eventtest.Only(events.ReaderSignedIn{}))

	user, _ := signInThroughCallback(t, client)

	dispatched.AssertDispatched(func(e events.ReaderSignedIn) bool { return e.UserID == user.ID })
	client.WithoutRedirects().Get("/login").AssertRedirect("/")
}

func TestTheCallbackReturnsToTheLocalPageTheLoginWasOpenedFrom(t *testing.T) {
	for landing, want := range map[string]string{
		"/user/did:plc:curator/recommendations": "/user/did:plc:curator/recommendations",
		"//elsewhere.example.com/page":          "/",
		"https://elsewhere.example.com/page":    "/",
		`/\elsewhere.example.com`:               "/",
	} {
		t.Run(landing, func(t *testing.T) {
			client := tests.New(t)
			installSignIn(client, &fakeSignIn{session: &oauth.ClientSessionData{AccountDID: "did:plc:firstvisit", SessionID: "sid-1"}})

			client.Get("/login?" + url.Values{"return": {landing}}.Encode()).AssertOK()
			client.WithoutRedirects().Get("/oauth/callback?state=s&code=c").AssertRedirect(want).AssertAuthenticated()
		})
	}
}

func TestTheCallbackCreatesTheReaderOnFirstSignIn(t *testing.T) {
	client := tests.New(t)
	installSignIn(client, &fakeSignIn{session: &oauth.ClientSessionData{AccountDID: "did:plc:firstvisit", SessionID: "sid-1"}})

	client.WithoutRedirects().Get("/oauth/callback?state=s&code=c").AssertRedirect("/").AssertAuthenticated()

	client.AssertDatabaseHas("users", db.Values{"did": "did:plc:firstvisit"})
}

func TestASignedInReaderStaysSignedInAcrossAMonthOfVisits(t *testing.T) {
	client := tests.New(t)
	signInThroughCallback(t, client)

	client.Travel(29 * 24 * time.Hour)
	client.WithoutRedirects().Get("/login").AssertRedirect("/")

	client.Travel(31 * 24 * time.Hour)
	client.WithoutRedirects().Get("/login").AssertOK().AssertGuest()
}

func TestAFailedCallbackGoesBackToTheLoginPageSignedOut(t *testing.T) {
	client := tests.New(t)
	installSignIn(client, &fakeSignIn{callbackErr: errors.New("invalid state")})

	client.WithoutRedirects().Get("/oauth/callback?state=bad").AssertStatus(303).AssertRedirect("/login?error=callback").AssertGuest()
}

func TestTheCallbackAdmitsOnlyInvitedAccountsDuringTheAlpha(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"ALPHA_ENABLED": "true", "ALPHA_ALLOWED_DIDS": "did:plc:allowed"}))
	dispatched := eventtest.New(client, eventtest.Only(events.ReaderSignedIn{}))
	denied := &fakeSignIn{session: &oauth.ClientSessionData{AccountDID: "did:plc:other", SessionID: "sid-1"}}
	installSignIn(client, denied)

	client.WithoutRedirects().Get("/oauth/callback?did=did:plc:allowed&state=s&code=c").
		AssertStatus(303).AssertRedirect("/login?error=alpha").AssertGuest()
	if len(denied.loggedOut) != 1 || denied.loggedOut[0] != "did:plc:other|sid-1" {
		t.Errorf("denied OAuth session cleanup = %v", denied.loggedOut)
	}
	dispatched.AssertNotDispatched[events.ReaderSignedIn]()

	installSignIn(client, &fakeSignIn{session: &oauth.ClientSessionData{AccountDID: "did:plc:allowed", SessionID: "sid-2"}})
	client.WithoutRedirects().Get("/oauth/callback?state=s&code=c").AssertRedirect("/").AssertAuthenticated()
}

func TestSignInRoutesShareOneBudgetPerClient(t *testing.T) {
	client := tests.New(t)
	installSignIn(client, &fakeSignIn{})

	for i := range 10 {
		client.WithoutRedirects().Post("/oauth/login", nil).AssertInvalid("handle")
		_ = i
	}
	client.Get("/oauth/callback").AssertTooManyRequests()
	client.WithIP("198.51.100.7").WithoutRedirects().Post("/oauth/login", nil).AssertInvalid("handle")

	client.Travel(time.Minute)
	client.WithoutRedirects().Post("/oauth/login", nil).AssertInvalid("handle")
}

func TestLogoutEndsThePDSSessionAndSignsTheReaderOut(t *testing.T) {
	client := tests.New(t)
	user, _ := signInThroughCallback(t, client)
	client.AssertDatabaseCount("oauth_sessions", 1)

	client.WithoutRedirects().Post("/oauth/logout", nil).AssertRedirect("/login").AssertGuest()

	client.AssertDatabaseCount("oauth_sessions", 0)
	client.AssertModelExists(&user)
	client.WithoutRedirects().Get("/login").AssertOK()
}

func TestLogoutHoldsTheSessionLockWhileItRevokes(t *testing.T) {
	client := tests.New(t)
	signInThroughCallback(t, client)
	spy := &lockSpy{}
	svc := services.From(client.Context())
	svc.Sessions = atsession.NewManager(spy, nil, svc.SafeClient, store.Store{}, svc.XRPCCooldown)

	client.WithoutRedirects().Post("/oauth/logout", nil).AssertRedirect("/login")

	if !spy.called {
		t.Fatal("logout never revoked the PDS session")
	}
	if !spy.heldDuringLogout {
		t.Error("Logout ran without holding the session lock, so an in-flight refresh could save the session row back after Logout deleted it")
	}
}

type lockSpy struct {
	called, heldDuringLogout bool
}

func (s *lockSpy) ResumeSession(context.Context, syntax.DID, string) (*oauth.ClientSession, error) {
	return &oauth.ClientSession{Data: &oauth.ClientSessionData{}}, nil
}

func (s *lockSpy) Logout(ctx context.Context, did syntax.DID, sid string) error {
	s.called = true
	waiting, cancel := context.WithTimeout(context.WithoutCancel(ctx), 200*time.Millisecond)
	defer cancel()
	unlock, err := store.Store{}.LockSession(waiting, did, sid)
	if err == nil {
		unlock()
	}
	s.heldDuringLogout = err != nil
	return nil
}

func TestLogoutWithoutASessionStillLandsOnTheLoginPage(t *testing.T) {
	client := tests.New(t)
	signIn := &fakeSignIn{}
	installSignIn(client, signIn)

	client.WithoutRedirects().Post("/oauth/logout", nil).AssertRedirect("/login")
}

func TestOnlyPostSignsOut(t *testing.T) {
	client := tests.New(t)

	client.Get("/oauth/logout").AssertMethodNotAllowed()
	client.Get("/oauth/login").AssertMethodNotAllowed()
}

func TestASignedInReaderIsSentFromTheLoginPageToTheDigest(t *testing.T) {
	client := tests.New(t)
	reader, _, _ := tests.SignIn(t, client)

	reader.WithoutRedirects().Get("/login").AssertRedirect("/")
}

func TestAReaderTheAllowlistDropsIsSignedOutOnTheNextRequest(t *testing.T) {
	client := tests.New(t, withProbeRoutes())
	signInThroughCallback(t, client)
	services.From(client.Context()).Allowlist = access.Allowlist{"did:plc:someoneelse": {}}

	client.GetJSON("/api/probe").AssertUnauthorized()
	client.Get("/api/probe").AssertGuest()
}

func TestAPermanentResumeFailureSignsTheReaderOut(t *testing.T) {
	client := tests.New(t, withProbeRoutes())
	signInThroughCallback(t, client)
	if _, err := db.Table("oauth_sessions").Delete(client.Context()); err != nil {
		t.Fatal(err)
	}

	client.WithoutRedirects().Get("/__probe/reader").AssertRedirect("/login").AssertGuest()
}

func TestATransientResumeFailureKeepsTheReaderSignedIn(t *testing.T) {
	client := tests.New(t, withProbeRoutes())
	signInThroughCallback(t, client)
	svc := services.From(client.Context())
	svc.Sessions = atsession.NewManager(cancelledResume{}, nil, svc.SafeClient, store.Store{}, svc.XRPCCooldown)

	client.WithoutRedirects().Get("/__probe/reader").AssertRedirect("/login").AssertAuthenticated()
}

type cancelledResume struct{}

func (cancelledResume) ResumeSession(context.Context, syntax.DID, string) (*oauth.ClientSession, error) {
	return nil, context.Canceled
}

func (cancelledResume) Logout(context.Context, syntax.DID, string) error { return nil }
