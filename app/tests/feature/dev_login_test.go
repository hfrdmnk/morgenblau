package feature_test

import (
	"maps"
	"strings"
	"testing"

	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/config"
	"go.laravel.com/eventtest"
	"go.laravel.com/laraveltest"

	"app/atsession"
	"app/events"
	"app/oauth/store"
	"app/services"
	"app/tests"
)

const devDID = syntax.DID("did:plc:devreaderexample")

func devLoginEnv(pds *tests.PDS, overrides map[string]string) map[string]string {
	env := map[string]string{
		"APP_ENV":           "local",
		"DEV_LOGIN_ENABLED": "true",
		"PLC_URL":           pds.URL,
		"ATPROTO_PDS":       pds.URL,
		"ATPROTO_HANDLE":    "dev.example",
		"ATPROTO_PASSWORD":  "example-password",
	}
	maps.Copy(env, overrides)
	return env
}

func devLoginClient(t *testing.T, overrides map[string]string) (*laraveltest.Client, *tests.PDS) {
	t.Helper()
	pds := tests.NewPDS(t)
	pds.DevAccount(devDID, "dev.example", "example-password")
	return tests.New(t, laraveltest.Env(devLoginEnv(pds, overrides))), pds
}

func TestDevLoginIsServedOnlyWhenTheLocalEnvironmentOptsIn(t *testing.T) {
	t.Setenv("CLOUDFLARE_ORIGIN_SECRET", "0123456789abcdef0123456789abcdef")
	for name, overrides := range map[string]map[string]string{
		"local without opt-in":     {"DEV_LOGIN_ENABLED": ""},
		"testing with opt-in":      {"APP_ENV": "testing"},
		"production with opt-in":   {"APP_ENV": "production", "APP_URL": "https://example.com"},
		"local without a password": {"ATPROTO_PASSWORD": ""},
	} {
		t.Run(name, func(t *testing.T) {
			client, pds := devLoginClient(t, overrides)
			client = client.WithHeader("X-Morgenblau-Origin-Secret", "0123456789abcdef0123456789abcdef")

			client.Get("/__dev/login").AssertNotFound()
			client.Post("/__dev/login", nil).AssertNotFound().AssertGuest()
			client.Get("/login").AssertOK().AssertProp("devLoginEnabled", false)
			if pds.DevSessions() != 0 {
				t.Errorf("a disabled dev login opened %d PDS sessions", pds.DevSessions())
			}
		})
	}
}

func TestDevLoginAnnouncesThatItIsAvailable(t *testing.T) {
	client, _ := devLoginClient(t, nil)

	client.Get("/__dev/login").AssertOK().AssertExactJSON(map[string]bool{"enabled": true}).AssertHeader("Cache-Control", "no-store")
	client.Get("/login").AssertOK().AssertProp("devLoginEnabled", true)
}

func TestDevLoginSignsInTheConfiguredAccount(t *testing.T) {
	client, pds := devLoginClient(t, nil)
	dispatched := eventtest.New(client, eventtest.Only(events.ReaderSignedIn{}))

	client.WithHeader("Sec-Fetch-Site", "").Post("/__dev/login", nil).AssertNoContent().AssertHeader("Cache-Control", "no-store").AssertAuthenticated()

	dispatched.AssertDispatchedTimes[events.ReaderSignedIn](1)
	client.AssertDatabaseCount("oauth_sessions", 1)
	if pds.DevSessions() != 1 {
		t.Errorf("dev login opened %d PDS sessions, want 1", pds.DevSessions())
	}
	client.WithoutRedirects().Get("/login").AssertRedirect("/")
}

func TestADevSessionResumesInAProcessThatDidNotSignIn(t *testing.T) {
	client, pds := devLoginClient(t, nil)
	client.Post("/__dev/login", nil).AssertNoContent()

	dev, err := atsession.LoadDevConfig(config.NewEnv(devLoginEnv(pds, nil)))
	if err != nil {
		t.Fatal(err)
	}
	svc := services.From(client.Context())
	svc.Sessions = atsession.NewManager(nil, dev, svc.SafeClient, store.Store{}, svc.XRPCCooldown)

	client.WithoutRedirects().Get("/login").AssertRedirect("/").AssertAuthenticated()
}

func TestAnInertiaDevLoginVisitsTheDigest(t *testing.T) {
	client, _ := devLoginClient(t, nil)

	client.WithHeader("X-Inertia", "true").Post("/__dev/login", nil).AssertConflict().AssertHeader("X-Inertia-Location", "/")
}

func TestDevLoginRefusesCrossSiteRequests(t *testing.T) {
	client, pds := devLoginClient(t, nil)

	client.WithHeader("Sec-Fetch-Site", "cross-site").WithHeader("Origin", "https://other.example.com").
		Post("/__dev/login", nil).AssertForbidden().AssertGuest()
	if pds.DevSessions() != 0 {
		t.Errorf("a cross-site dev login opened %d PDS sessions", pds.DevSessions())
	}
}

func TestAFailedDevLoginDoesNotLeakTheUpstreamError(t *testing.T) {
	client, _ := devLoginClient(t, map[string]string{"ATPROTO_PASSWORD": "wrong-password"})

	res := client.Post("/__dev/login", nil).AssertStatus(502).
		AssertSee("Could not sign in to the development account. Check the server credentials and try again.").AssertGuest()
	if strings.Contains(res.Body, "AuthenticationRequired") || strings.Contains(res.Body, "password") {
		t.Errorf("body leaked the upstream error: %q", res.Body)
	}
}

func TestDevLoginCannotBypassTheAlpha(t *testing.T) {
	client, _ := devLoginClient(t, map[string]string{"ALPHA_ENABLED": "true", "ALPHA_ALLOWED_DIDS": "did:plc:someoneelse"})

	client.Post("/__dev/login", nil).AssertForbidden().AssertSee("This account is not invited to the Morgenblau alpha.").AssertGuest()
}
