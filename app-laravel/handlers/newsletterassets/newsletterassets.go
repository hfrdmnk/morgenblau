package newsletterassets

import (
	"strings"

	"go.laravel.com/web"

	"app/models"
	"app/newsletters"
)

func Show(r *web.Request) *web.Response {
	asset, err := newsletters.FindInlineAsset(r, models.CurrentUser(r).ID, r.PathValue("token"))
	if err != nil {
		return web.Fail(err).WithHeader("Cache-Control", "private, no-store")
	}
	res := web.Text(string(asset.Data)).
		WithHeader("Content-Type", asset.MediaType).
		WithHeader("Cache-Control", "private, no-store").
		WithHeader("X-Content-Type-Options", "nosniff")
	if asset.ETag != "" {
		res.WithHeader("ETag", `"`+strings.Trim(asset.ETag, `"`)+`"`)
	}
	return res
}
