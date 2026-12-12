package tests

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/bluesky-social/indigo/atproto/atclient"
	"github.com/bluesky-social/indigo/atproto/auth/oauth"
	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/laraveltest"

	"app/atsession"
	"app/atxrpc"
	"app/oauth/grants"
	"app/oauth/localflow"
	"app/services"
)

func (p *PDS) serveOAuth(w http.ResponseWriter, r *http.Request) bool {
	switch r.URL.Path {
	case "/.well-known/oauth-protected-resource":
		reply(w, map[string]any{"resource": p.URL, "authorization_servers": []string{p.URL}})
	case "/.well-known/oauth-authorization-server":
		reply(w, map[string]any{
			"issuer":                                           p.URL,
			"authorization_endpoint":                           p.URL + "/oauth/authorize",
			"token_endpoint":                                   p.URL + "/oauth/token",
			"pushed_authorization_request_endpoint":            p.URL + "/oauth/par",
			"response_types_supported":                         []string{"code"},
			"grant_types_supported":                            []string{"authorization_code", "refresh_token"},
			"code_challenge_methods_supported":                 []string{"S256"},
			"token_endpoint_auth_methods_supported":            []string{"none", "private_key_jwt"},
			"token_endpoint_auth_signing_alg_values_supported": []string{"ES256"},
			"scopes_supported":                                 []string{"atproto"},
			"authorization_response_iss_parameter_supported":   true,
			"require_pushed_authorization_requests":            true,
			"dpop_signing_alg_values_supported":                []string{"ES256"},
			"client_id_metadata_document_supported":            true,
		})
	case "/oauth/par":
		if err := r.ParseForm(); err != nil {
			fail(w, http.StatusBadRequest, "invalid_request")
			return true
		}
		p.requested = append(p.requested, r.PostForm.Get("scope"))
		p.requestedClients = append(p.requestedClients, r.PostForm.Get("client_id"))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		reply(w, map[string]any{"request_uri": "urn:ietf:params:oauth:request_uri:req-" + strconv.Itoa(len(p.requested)), "expires_in": 60})
	default:
		return false
	}
	return true
}

func (p *PDS) RequestedScopes() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.requested)
}

func (p *PDS) RequestedClients() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.requestedClients)
}

func (p *PDS) InstallOAuth(client *laraveltest.Client) {
	p.Install(client)
	svc := services.From(client.Context())
	app := services.NewOAuthApp(svc.OAuthClient.Indigo, p.Client(), pdsDirectory{p})
	svc.SignIn = localflow.App{ClientApp: app, PDS: p.URL}
	svc.ImportGrants = grants.Flow{App: app, Client: svc.OAuthClient.Imports, LocalPDS: p.URL}
}

const GrantState = "grant-state"

type Grants struct {
	PDS         *PDS
	Refusal     string
	Unreachable bool
	Scopes      []string
	Revoked     int
	did         syntax.DID
}

func (g *Grants) Install(client *laraveltest.Client) *Grants {
	services.From(client.Context()).ImportGrants = g
	return g
}

func (g *Grants) Start(_ context.Context, did syntax.DID, scope string) (string, string, error) {
	g.did = did
	g.Scopes = append(g.Scopes, scope)
	if g.Unreachable {
		return "", "", errors.New("PAR request failed (HTTP 400): invalid_scope")
	}
	return "https://host.example.com/oauth/authorize?request_uri=urn%3Aexample", GrantState, nil
}

func (g *Grants) Finish(_ context.Context, params url.Values) (*atsession.Session, func(context.Context), error) {
	if g.Refusal != "" {
		return nil, nil, &oauth.AuthRequestCallbackError{ErrorCode: g.Refusal}
	}
	client := atxrpc.New(g.PDS.URL, g.PDS.Client(), &atxrpc.HostCooldown{})
	client.AccountDID = &g.did
	token := "grant-" + params.Get("code")
	client.Auth = &atclient.PasswordAuth{Session: atclient.PasswordSessionData{AccessToken: token, AccountDID: g.did, Host: g.PDS.URL}}
	return atsession.NewPassword(client, token), func(context.Context) { g.Revoked++ }, nil
}
