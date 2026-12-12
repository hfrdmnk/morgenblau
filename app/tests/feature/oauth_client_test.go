package feature_test

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/oauth/store"
	"app/tests"
)

func oauthKey(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

func oauthClientEnv(t *testing.T, published bool) laraveltest.Option {
	env := map[string]string{
		"BLUESKY_OAUTH_PRIVATE_KEY": oauthKey(t),
		"BLUESKY_OAUTH_SCOPE":       "atproto include:blue.morgen.access repo:site.standard.graph.subscription",
		"BLUESKY_OAUTH_CLIENT_NAME": "Morgenblau",
		"BLUESKY_OAUTH_CLIENT_URI":  "http://localhost:8000",
	}
	if published {
		maps.Copy(env, map[string]string{
			"BLUESKY_OAUTH_CLIENT_URI": "https://app.example.com",
			"BLUESKY_CLIENT_ID":        "https://app.example.com/oauth-client-metadata.json",
			"BLUESKY_REDIRECT":         "https://app.example.com/oauth/callback",
		})
	}
	return laraveltest.Env(env)
}

func TestTheClientMetadataDescribesThePublishedClient(t *testing.T) {
	client := tests.New(t, oauthClientEnv(t, true))

	res := client.Get("/oauth-client-metadata.json").AssertOK().
		AssertHeader("Content-Type", "application/json").
		AssertHeader("Cache-Control", "public, max-age=300").
		AssertHeaderMissing("Set-Cookie").
		AssertJSONPath("client_id", "https://app.example.com/oauth-client-metadata.json").
		AssertJSONPath("redirect_uris", []any{"https://app.example.com/oauth/callback"}).
		AssertJSONPath("jwks_uri", "https://app.example.com/oauth-jwks.json").
		AssertJSONPath("token_endpoint_auth_method", "private_key_jwt").
		AssertJSONPath("dpop_bound_access_tokens", true).
		AssertJSONPath("scope", "atproto include:blue.morgen.access repo:site.standard.graph.subscription").
		AssertJSONPath("client_name", "Morgenblau").
		AssertJSONPath("client_uri", "https://app.example.com")
	assertEncoderOutput(t, res.Body)
}

func TestOnlyTheImportClientAsksForOtherAppsSpaces(t *testing.T) {
	client := tests.New(t, oauthClientEnv(t, true))

	res := client.Get("/oauth-import-client-metadata.json").AssertOK().
		AssertHeader("Content-Type", "application/json").
		AssertJSONPath("client_id", "https://app.example.com/oauth-import-client-metadata.json").
		AssertJSONPath("redirect_uris", []any{"https://app.example.com/oauth/callback"}).
		AssertJSONPath("jwks_uri", "https://app.example.com/oauth-jwks.json").
		AssertJSONPath("token_endpoint_auth_method", "private_key_jwt").
		AssertJSONPath("scope", "atproto space:at.glean.personal?skey=self&collection=at.glean.subscription&action=read space:app.skyreader.space.subscriptions?skey=self&collection=app.skyreader.feed.subscription&action=read").
		AssertJSONPath("client_name", "Morgenblau")
	assertEncoderOutput(t, res.Body)
}

func TestTheLoopbackClientMetadataHasNoJWKSURI(t *testing.T) {
	client := tests.New(t, oauthClientEnv(t, false))

	client.Get("/oauth-client-metadata.json").AssertOK().AssertJSONMissingPath("jwks_uri")
}

func TestTheJWKSPublishesOnlyThePublicKey(t *testing.T) {
	client := tests.New(t, oauthClientEnv(t, true))

	res := client.Get("/oauth-jwks.json").AssertOK().
		AssertHeader("Content-Type", "application/json").
		AssertHeader("Cache-Control", "public, max-age=300").
		AssertJSONCount("keys", 1).
		AssertJSONPath("keys.0.kty", "EC").
		AssertJSONPath("keys.0.crv", "P-256").
		AssertJSONPath("keys.0.kid", "primary").
		AssertJSONMissingPath("keys.0.d")
	assertEncoderOutput(t, res.Body)
}

func TestTheOAuthClientDocumentsAllowAnyOrigin(t *testing.T) {
	client := tests.New(t, oauthClientEnv(t, true))

	for _, path := range []string{"/oauth-client-metadata.json", "/oauth-import-client-metadata.json", "/oauth-jwks.json"} {
		client.WithHeader("Origin", "https://client.example.com").Get(path).AssertOK().
			AssertHeader("Access-Control-Allow-Origin", "*").
			AssertHeaderMissing("Access-Control-Allow-Credentials")
		client.Get(path).AssertOK().AssertHeaderMissing("Access-Control-Allow-Origin")
	}
}

func assertEncoderOutput(t *testing.T, body string) {
	t.Helper()
	var compact bytes.Buffer
	if err := json.Compact(&compact, []byte(body)); err != nil {
		t.Fatal(err)
	}
	if body != compact.String()+"\n" {
		t.Errorf("body is not compact json.Encoder output with one trailing newline: %q", body)
	}
}

func TestWithOnlyAScopeAndKeyTheAppSignsInAsALoopbackClient(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"BLUESKY_OAUTH_PRIVATE_KEY": oauthKey(t),
		"BLUESKY_OAUTH_SCOPE":       "atproto",
		"BLUESKY_OAUTH_CLIENT_NAME": "",
		"BLUESKY_OAUTH_CLIENT_URI":  "",
		"BLUESKY_CLIENT_ID":         "",
		"BLUESKY_REDIRECT":          "",
	}))

	client.Get("/login").AssertOK().AssertInertia("Auth/Login")
	client.WithoutRedirects().From("/login").Post("/oauth/login", map[string][]string{"handle": {"reader.example"}}).
		AssertFound().AssertRedirect("/login").AssertInvalid("handle")
	client.Get("/oauth-client-metadata.json").AssertOK().
		AssertJSONPath("redirect_uris", []any{"http://127.0.0.1:8000/oauth/callback"}).
		AssertJSONPath("token_endpoint_auth_method", "none").
		AssertJSONMissingPath("jwks_uri")
}

func TestOutsideLocalOnlyCloudflareReachesTheApp(t *testing.T) {
	const secret = "0123456789abcdef0123456789abcdef"
	t.Setenv("CLOUDFLARE_ORIGIN_SECRET", secret)
	client := tests.New(t, laraveltest.Env(map[string]string{"APP_ENV": "production", "APP_URL": "https://example.com"}))

	for _, tc := range []struct {
		name, method, path, header string
		status                     int
	}{
		{"cloudflare request", "GET", "/login", secret, 200},
		{"cloudflare API request", "GET", "/api/probe-missing", secret, 404},
		{"direct request", "GET", "/login", "", 403},
		{"wrong secret", "GET", "/login", "0123456789abcdef0123456789abcdeX", 403},
		{"secret with a suffix", "GET", "/login", secret + "0", 403},
		{"secret prefix", "GET", "/login", secret[:16], 403},
		{"health check", "GET", "/up", "", 200},
		{"retired health path", "GET", "/api/health", "", 403},
		{"ACME HTTP-01 challenge", "GET", "/.well-known/acme-challenge/token-value", "", 404},
		{"other well-known path", "GET", "/.well-known/oauth-protected-resource", "", 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := client
			if tc.header != "" {
				request = client.WithHeader("X-Morgenblau-Origin-Secret", tc.header)
			}
			if tc.method == "POST" {
				request.Post(tc.path, nil).AssertStatus(tc.status)
				return
			}
			request.Get(tc.path).AssertStatus(tc.status)
		})
	}
}

func TestWithoutAnOriginSecretNothingButTheHealthCheckIsServed(t *testing.T) {
	t.Setenv("CLOUDFLARE_ORIGIN_SECRET", " ")
	client := tests.New(t, laraveltest.Env(map[string]string{"APP_ENV": "production", "APP_URL": "https://example.com"}))

	client.Get("/login").AssertForbidden()
	client.WithHeader("X-Morgenblau-Origin-Secret", "").Get("/login").AssertForbidden()
	client.Get("/up").AssertOK()
}

func TestOrdinarySignInNeverAsksForAnotherAppsList(t *testing.T) {
	const (
		signIn    = "atproto include:blue.morgen.access repo:site.standard.graph.subscription"
		glean     = "space:at.glean.personal?skey=self&collection=at.glean.subscription&action=read"
		skyreader = "space:app.skyreader.space.subscriptions?skey=self&collection=app.skyreader.feed.subscription&action=read"
	)
	client := tests.New(t, oauthClientEnv(t, false))
	user := client.Create(factories.User)
	pds := tests.NewPDS(t)
	pds.InstallOAuth(client)
	pds.AddAccount(syntax.DID(user.DID), *user.Handle)

	client.WithoutRedirects().Post("/oauth/login", url.Values{"handle": {*user.Handle}}).AssertFound()
	reader := pds.SignIn(t, client, user)
	tests.InertiaJSON(t, reader.WithoutRedirects().From("http://localhost/settings/import").WithHeader("X-Inertia-Version", tests.AssetVersion(reader, "/settings/import")),
		http.MethodPost, "/sources/import/private", map[string]any{"provider": "glean"}).AssertConflict()

	if got := pds.RequestedScopes(); !slices.Equal(got, []string{signIn, "atproto " + glean}) {
		t.Errorf("requested scopes = %q, want sign-in without any other app's list and the import trip with only its own", got)
	}
	if got := pds.RequestedClients(); len(got) != 2 || !strings.Contains(got[0], "scope="+url.QueryEscape(signIn)) || !strings.Contains(got[1], url.QueryEscape(glean)) || strings.Contains(got[0], url.QueryEscape(glean)) {
		t.Errorf("client ids = %q, want sign-in through a client declaring only its own scopes and the import trip through the import client", got)
	}
	client.Get("/oauth-client-metadata.json").AssertOK().AssertJSONPath("scope", signIn)
	client.Get("/oauth-import-client-metadata.json").AssertOK().AssertJSONPath("scope", "atproto "+glean+" "+skyreader)

	sessions := countRows(t, client, "oauth_sessions")
	stray := url.Values{"state": {importAuthRequest(t, client, glean)}, "iss": {pds.URL}, "code": {"c1"}}
	client.WithoutRedirects().Get("/oauth/callback?" + stray.Encode()).
		AssertStatus(http.StatusSeeOther).AssertRedirect("/sources/import/private?" + stray.Encode())
	if countRows(t, client, "oauth_sessions") != sessions {
		t.Error("a callback for an import grant without its reader's session stored a session")
	}
}

func countRows(t *testing.T, client *laraveltest.Client, table string) int {
	t.Helper()
	count, err := db.Table(table).Count(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	return count
}

func importAuthRequest(t *testing.T, client *laraveltest.Client, scope string) string {
	t.Helper()
	states, err := db.Table("oauth_auth_requests").Pluck[string](client.Context(), "state")
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range states {
		if info, err := (store.Store{}).GetAuthRequestInfo(client.Context(), state); err == nil && slices.Contains(info.Scopes, scope) {
			return state
		}
	}
	t.Fatalf("no auth request asked for %s", scope)
	return ""
}
