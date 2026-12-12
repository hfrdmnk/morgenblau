package config

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/bluesky-social/indigo/atproto/atcrypto"
	"github.com/bluesky-social/indigo/atproto/auth/oauth"

	oauthscopes "app/oauth/scopes"
)

type Config struct {
	Indigo     *oauth.ClientConfig
	Imports    *oauth.ClientConfig
	JWKSURI    string
	ClientName string
	ClientURI  string
}

func Load(env map[string]string, port int) (*Config, error) {
	scope := strings.TrimSpace(env["BLUESKY_OAUTH_SCOPE"])
	if scope == "" {
		return nil, fmt.Errorf("BLUESKY_OAUTH_SCOPE is required")
	}
	scopes := strings.Fields(scope)
	if !slices.Contains(scopes, "atproto") {
		return nil, fmt.Errorf("BLUESKY_OAUTH_SCOPE must include 'atproto'")
	}

	priv, err := parsePrivateKey(env["BLUESKY_OAUTH_PRIVATE_KEY"])
	if err != nil {
		return nil, fmt.Errorf("BLUESKY_OAUTH_PRIVATE_KEY: %w", err)
	}

	clientID := strings.TrimSpace(env["BLUESKY_CLIENT_ID"])
	var ic, imports oauth.ClientConfig
	var jwksURI string
	if clientID == "" {
		// atproto spec reserves client_id=http://localhost for public clients, so no secret here.
		callback := fmt.Sprintf("http://127.0.0.1:%d/oauth/callback", port)
		ic = oauth.NewLocalhostConfig(callback, scopes)
		imports = oauth.NewLocalhostConfig(callback, oauthscopes.ImportClient())
	} else {
		redirect := strings.TrimSpace(env["BLUESKY_REDIRECT"])
		if redirect == "" {
			return nil, fmt.Errorf("BLUESKY_REDIRECT is required when BLUESKY_CLIENT_ID is set")
		}
		importsID, err := beside(clientID, "/oauth-import-client-metadata.json")
		if err != nil {
			return nil, fmt.Errorf("derive the import client_id: %w", err)
		}
		if jwksURI, err = beside(clientID, "/oauth-jwks.json"); err != nil {
			return nil, fmt.Errorf("derive jwks_uri: %w", err)
		}
		ic = oauth.NewPublicConfig(clientID, redirect, scopes)
		imports = oauth.NewPublicConfig(importsID, redirect, oauthscopes.ImportClient())
		for _, client := range []*oauth.ClientConfig{&ic, &imports} {
			if err := client.SetClientSecret(priv, "primary"); err != nil {
				return nil, fmt.Errorf("set client secret: %w", err)
			}
		}
	}

	return &Config{
		Indigo:     &ic,
		Imports:    &imports,
		JWKSURI:    jwksURI,
		ClientName: strings.TrimSpace(env["BLUESKY_OAUTH_CLIENT_NAME"]),
		ClientURI:  strings.TrimSpace(env["BLUESKY_OAUTH_CLIENT_URI"]),
	}, nil
}

func beside(clientID, path string) (string, error) {
	u, err := url.Parse(clientID)
	if err != nil {
		return "", err
	}
	u.Path = path
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), nil
}

func parsePrivateKey(encoded string) (atcrypto.PrivateKey, error) {
	encoded = strings.TrimSpace(encoded)
	if encoded == "" {
		return nil, fmt.Errorf("not set")
	}
	pemBytes, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("base64 decode: %w", err)
	}
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, fmt.Errorf("PEM decode produced no block")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("PKCS#8 parse: %w", err)
	}
	ecKey, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("expected ECDSA private key, got %T", parsed)
	}
	if ecKey.Curve != elliptic.P256() {
		return nil, fmt.Errorf("expected P-256 curve, got %s", ecKey.Curve.Params().Name)
	}
	ecdhKey, err := ecKey.ECDH()
	if err != nil {
		return nil, fmt.Errorf("convert to ECDH: %w", err)
	}
	return atcrypto.ParsePrivateBytesP256(ecdhKey.Bytes())
}
