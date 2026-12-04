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
	"testing"

	"go.laravel.com/laraveltest"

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

	for _, path := range []string{"/oauth-client-metadata.json", "/oauth-jwks.json"} {
		client.Get(path).AssertOK().
			AssertHeader("Access-Control-Allow-Origin", "*").
			AssertHeader("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS, PATCH").
			AssertHeader("Access-Control-Allow-Headers", "Accept, Authorization, Content-Type, X-CSRF-Token").
			AssertHeader("Access-Control-Allow-Credentials", "false")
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
	client.WithoutRedirects().Post("/oauth/login", map[string][]string{"handle": {"reader.example"}}).
		AssertStatus(303).AssertRedirect("/login?error=handle&handle=reader.example")
	client.Get("/oauth-client-metadata.json").AssertOK().
		AssertJSONPath("redirect_uris", []any{"http://127.0.0.1:8000/oauth/callback"}).
		AssertJSONPath("token_endpoint_auth_method", "none").
		AssertJSONMissingPath("jwks_uri")
}

func TestHealthReportsTheDatabase(t *testing.T) {
	client := tests.New(t)

	client.Get("/api/health").AssertOK().AssertExactJSON(map[string]string{"status": "up"}).AssertHeaderMissing("Set-Cookie")
	client.Post("/api/health", nil).AssertMethodNotAllowed()
	client.Get("/up").AssertOK()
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
		{"Fly health check", "GET", "/api/health", "", 200},
		{"health path on another verb", "POST", "/api/health", "", 403},
		{"health path prefix", "GET", "/api/healthz", "", 403},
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
	client.Get("/api/health").AssertOK()
}
