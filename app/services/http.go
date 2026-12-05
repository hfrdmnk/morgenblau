package services

import "go.laravel.com/httpclient"

func (s *Services) SafeHTTP() *httpclient.Client {
	return httpclient.Transport(s.SafeClient.Transport).CheckRedirect(s.SafeClient.CheckRedirect)
}
