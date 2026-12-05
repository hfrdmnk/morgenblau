package services

import (
	"go.laravel.com/httpclient"

	"app/safehttp"
)

func (s *Services) SafeHTTP() *httpclient.Client {
	return httpclient.Transport(s.SafeClient.Transport).CheckRedirect(s.SafeClient.CheckRedirect).UserAgent(safehttp.UserAgent)
}
