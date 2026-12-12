package oauthclient

import (
	"bytes"
	"encoding/json"

	"github.com/bluesky-social/indigo/atproto/auth/oauth"
	"go.laravel.com/web"

	oauthconfig "app/oauth/config"
	"app/services"
)

func Metadata(r *web.Request) *web.Response {
	return metadata(r, func(cfg *oauthconfig.Config) *oauth.ClientConfig { return cfg.Indigo })
}

func ImportMetadata(r *web.Request) *web.Response {
	return metadata(r, func(cfg *oauthconfig.Config) *oauth.ClientConfig { return cfg.Imports })
}

func metadata(r *web.Request, client func(*oauthconfig.Config) *oauth.ClientConfig) *web.Response {
	svc := services.From(r)
	if svc.OAuthClient == nil {
		return web.Fail(svc.OAuthErr)
	}
	cfg := svc.OAuthClient
	meta := client(cfg).ClientMetadata()
	if cfg.JWKSURI != "" {
		meta.JWKSURI = &cfg.JWKSURI
	}
	if cfg.ClientName != "" {
		meta.ClientName = &cfg.ClientName
	}
	if cfg.ClientURI != "" {
		meta.ClientURI = &cfg.ClientURI
	}
	return document(meta)
}

func JWKS(r *web.Request) *web.Response {
	svc := services.From(r)
	if svc.OAuthClient == nil {
		return web.Fail(svc.OAuthErr)
	}
	return document(svc.OAuthClient.Indigo.PublicJWKS())
}

func document(value any) *web.Response {
	var body bytes.Buffer
	if err := json.NewEncoder(&body).Encode(value); err != nil {
		return web.Fail(err)
	}
	return web.Text(body.String()).
		WithHeader("Content-Type", "application/json").
		WithHeader("Cache-Control", "public, max-age=300")
}
