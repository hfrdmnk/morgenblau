package actions

import (
	"context"
	"net/http"

	"go.laravel.com/httpclient"
)

func GetImage(ctx context.Context, client *httpclient.Client, src string) (*http.Response, error) {
	return client.EnsureSuccessful().Stream(ctx, http.MethodGet, src)
}
