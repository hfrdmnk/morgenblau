package feature_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/eventtest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/access"
	"app/events"
	"app/models"
	"app/oauth/store"
	"app/services"
	"app/tests"
)

const formContent = "application/x-www-form-urlencoded"

const unauthenticatedBody = `{"code":"unauthenticated","message":"Your session ended. Sign in again."}`

func TestGuestsAreSentToTheLoginPageAndAPICallsGetTheSessionEndedEnvelope(t *testing.T) {
	client := tests.New(t, withProbeRoutes())

	client.WithoutRedirects().Get("/__probe/reader").AssertRedirect("/login")
	client.WithoutRedirects().WithHeader("Accept", "application/json").Get("/__probe/reader").AssertRedirect("/login")
	client.Get("/api/probe").AssertUnauthorized().AssertExactJSON(map[string]string{
		"code": "unauthenticated", "message": "Your session ended. Sign in again.",
	})
	client.Get("/api/probe").AssertSee(unauthenticatedBody)
}

func TestRedirectsOnLaravelCloudPointAtTheForwardedHTTPSHost(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"LARAVEL_CLOUD": "true"})).WithoutRedirects().
		WithHeader("X-Forwarded-Proto", "https").WithHeader("X-Forwarded-Host", "app.example.com")

	client.Get("/library").AssertFound().AssertHeader("Location", "https://app.example.com/login")
	client.Post("/oauth/logout", nil).AssertHeader("Location", "https://app.example.com/login")
}

func TestGuestsGetTheSessionEndedEnvelopeFromJSONLookups(t *testing.T) {
	client := tests.New(t)

	for _, path := range []string{"/entries", "/saves", "/sources/feeds", "/sources/newsletters"} {
		client.WithoutRedirects().Get(path).AssertUnauthorized().AssertSee(unauthenticatedBody)
	}
	client.WithoutRedirects().Post("/entry/example/open", nil).AssertUnauthorized().AssertSee(unauthenticatedBody)
}

func TestASignedInReaderReachesTheAppWithTheirPDSSession(t *testing.T) {
	client := tests.New(t, withProbeRoutes())
	reader, user, _ := tests.SignIn(t, client)

	reader.Get("/__probe/reader").AssertOK().AssertExactJSON(map[string]string{"did": user.DID})
	reader.Get("/api/probe").AssertOK().AssertExactJSON(map[string]string{"did": user.DID})
}

func TestAdminPagesAreHiddenFromEveryoneButAdmins(t *testing.T) {
	client := tests.New(t, withProbeRoutes())

	client.WithoutRedirects().Get("/admin/probe").AssertRedirect("/login")
	client.Get("/api/admin/probe").AssertUnauthorized()

	reader, user, _ := tests.SignIn(t, client)
	reader.Get("/admin/probe").AssertNotFound()
	reader.Get("/api/admin/probe").AssertNotFound().AssertExactJSON(map[string]string{"code": "not_found", "message": "not found"})

	admins, err := access.ParseAdmins(user.DID)
	if err != nil {
		t.Fatal(err)
	}
	services.From(client.Context()).Admins = admins
	reader.Get("/admin/probe").AssertOK().AssertExactJSON(map[string]bool{"admin": true})
	reader.Get("/api/admin/probe").AssertOK().AssertExactJSON(map[string]bool{"admin": true})
}

func TestAnAdminOutsideTheAlphaAllowlistIsStillSignedOut(t *testing.T) {
	client := tests.New(t, withProbeRoutes())
	reader, user, _ := tests.SignIn(t, client)
	svc := services.From(client.Context())
	svc.Admins = access.Admins{syntax.DID(user.DID): {}}
	svc.Allowlist = access.Allowlist{}

	reader.WithoutRedirects().Get("/admin/probe").AssertRedirect("/login").AssertGuest()
}

func TestRequestBodiesAreCappedAtOneMiBAndFeedbackAtThirteen(t *testing.T) {
	client := tests.New(t, withProbeRoutes())
	reader, _, _ := tests.SignIn(t, client)

	reader = reader.WithoutRedirects()
	form := func(field string, size int) []byte {
		return append([]byte(field+"="), bytes.Repeat([]byte("a"), size-len(field)-1)...)
	}

	reader.PostBody("/sources", formContent, form("feedUrl", 1<<20)).AssertFound().AssertInvalid("feedUrl")
	reader.PostBody("/sources", formContent, form("feedUrl", 1<<20+1)).AssertStatus(413)
	reader.PostBody("/feedback", formContent, form("message", 13<<20)).AssertFound()
	reader.PostBody("/feedback", formContent, form("message", 13<<20+1)).AssertStatus(413)
}

func TestPDSWritesWaitForTheReadersSessionLock(t *testing.T) {
	client := tests.New(t, withProbeRoutes())
	reader, user, _ := tests.SignIn(t, client)
	row, err := model.Query[models.OAuthSession]().WhereEq("user_id", user.ID).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	const held = 150 * time.Millisecond
	hold := func() {
		unlock, err := store.Store{}.LockSession(client.Context(), syntax.DID(user.DID), row.SessionID)
		if err != nil {
			t.Fatal(err)
		}
		time.AfterFunc(held, unlock)
	}

	hold()
	start := time.Now()
	reader.Get("/api/probe/write").AssertNoContent()
	if waited := time.Since(start); waited >= held {
		t.Errorf("a read waited %v for the session lock", waited)
	}
	time.Sleep(held)

	hold()
	start = time.Now()
	reader.PostJSON("/api/probe/write", nil).AssertNoContent()
	if waited := time.Since(start); waited < held {
		t.Errorf("a write ran after %v, before the session lock was released", waited)
	}
}

func TestTheReaderIsSharedWithEveryPage(t *testing.T) {
	client := tests.New(t, withProbeRoutes())

	client.Get("/__probe/page").AssertOK().AssertProp("auth.user", nil)

	reader, user, pds := tests.SignIn(t, client)
	pds.Put("app.bsky.actor.profile", "self", map[string]any{"$type": "app.bsky.actor.profile", "displayName": "Example Reader"})
	reader.Get("/__probe/page").AssertOK().
		AssertProp("auth.user.did", user.DID).
		AssertProp("auth.user.handle", *user.Handle).
		AssertProp("auth.user.displayName", "Example Reader").
		AssertProp("auth.user.avatar", nil).
		AssertProp("auth.user.isAdmin", false).
		AssertProp("auth.user.feedbackEnabled", false).
		AssertProp("auth.user.newsletterAddress", nil)
}

func TestTheSharedReaderFallsBackToTheStoredHandleWhenTheProfileIsUnreachable(t *testing.T) {
	client := tests.New(t, withProbeRoutes())
	reader, user, pds := tests.SignIn(t, client)
	pds.Close()

	reader.Get("/__probe/page").AssertOK().
		AssertProp("auth.user.did", user.DID).
		AssertProp("auth.user.handle", *user.Handle)
}

func TestEnteringTheAppOnAFullPageLoadAnnouncesTheReader(t *testing.T) {
	client := tests.New(t, withProbeRoutes())
	dispatched := eventtest.New(client, eventtest.Only(events.ReaderEntered{}))

	client.WithHeader("Accept", "text/html").Get("/__probe/page").AssertOK()
	dispatched.AssertNothingDispatched()

	reader, user, _ := tests.SignIn(t, client)
	page := reader.WithHeader("Accept", "text/html").Get("/__probe/page").AssertOK()
	dispatched.AssertDispatched(func(e events.ReaderEntered) bool { return e.UserID == user.ID })
	dispatched.AssertDispatchedTimes[events.ReaderEntered](1)

	page.Reload().AssertOK().AssertProp("auth.user.did", user.DID)
	reader.Get("/api/probe").AssertOK()
	reader.WithHeader("Accept", "text/html").WithHeader("Sec-Fetch-Dest", "empty").Get("/__probe/page").AssertOK()
	dispatched.AssertDispatchedTimes[events.ReaderEntered](1)
}
