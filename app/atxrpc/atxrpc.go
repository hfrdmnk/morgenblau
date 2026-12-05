package atxrpc

import (
	"net/http"

	"github.com/bluesky-social/indigo/atproto/atclient"

	"app/safehttp"
)

func New(host string, httpClient *http.Client, cooldown *HostCooldown) *atclient.APIClient {
	c := atclient.NewAPIClient(host)
	c.Client = withCooldown(httpClient, cooldown)
	c.Headers.Set("User-Agent", safehttp.UserAgent)
	return c
}

func withCooldown(base *http.Client, cd *HostCooldown) *http.Client {
	clone := &http.Client{}
	if base != nil {
		*clone = *base
	}
	inner := clone.Transport
	if inner == nil {
		inner = http.DefaultTransport
	}
	clone.Transport = &cooldownTransport{inner: inner, cooldown: cd}
	return clone
}
