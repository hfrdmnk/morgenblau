package oauthclient

import (
	"bytes"
	"encoding/json"

	"go.laravel.com/web"

	"app/services"
)

func Metadata(r *web.Request) *web.Response {
	svc := services.From(r)
	if svc.OAuthClient == nil {
		return web.Fail(svc.OAuthErr)
	}
	cfg := svc.OAuthClient
	meta := cfg.Indigo.ClientMetadata()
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
		WithHeader("Cache-Control", "public, max-age=300").
		WithHeader("Access-Control-Allow-Origin", "*").
		WithHeader("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS, PATCH").
		WithHeader("Access-Control-Allow-Headers", "Accept, Authorization, Content-Type, X-CSRF-Token").
		WithHeader("Access-Control-Allow-Credentials", "false")
}
