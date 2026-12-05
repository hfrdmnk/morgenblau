package favicons

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/httpclient"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
	"app/services"
)

const (
	fetchTimeout = 5 * time.Second
	maxBytes     = 4 * 1024 * 1024
)

type lookup struct {
	Feed string `json:"feed"`
}

func (f *lookup) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Feed, rule.Required))
}

func Show(r *web.Request) *web.Response {
	query, err := r.Query[lookup]()
	if err != nil {
		return web.Fail(err)
	}
	icon, err := model.Query[models.Feed]().WhereEq("feed_url", query.Feed).Value[*string](r, "icon_url")
	if db.IsNotFound(err) || err == nil && (icon == nil || *icon == "") {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	body, contentType, err := fetch(r, services.From(r).SafeHTTP(), *icon)
	if err != nil {
		slog.WarnContext(r, "favicon: upstream failed", "url", *icon, "err", err)
		return web.Abort(http.StatusBadGateway)
	}
	return web.Text(string(body)).
		WithHeader("Content-Type", contentType).
		WithHeader("Cache-Control", "private, max-age=86400")
}

func fetch(ctx context.Context, client *httpclient.Client, iconURL string) ([]byte, string, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	resp, err := actions.GetImage(ctx, client, iconURL)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	contentType := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(strings.ToLower(contentType), "image/") {
		return nil, "", errUpstream("not an image: " + contentType)
	}
	if resp.ContentLength > maxBytes {
		return nil, "", errUpstream("over the size cap")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(body) > maxBytes {
		return nil, "", errUpstream("over the size cap")
	}
	return body, contentType, nil
}

type errUpstream string

func (e errUpstream) Error() string { return string(e) }
