package actions

import (
	"context"
	"net/http"

	"go.laravel.com/httpclient"

	"app/safehttp"
)

func GetImage(ctx context.Context, client *httpclient.Client, src string) (*http.Response, error) {
	return client.UserAgent(safehttp.UserAgent).EnsureSuccessful().Stream(ctx, http.MethodGet, src)
}
