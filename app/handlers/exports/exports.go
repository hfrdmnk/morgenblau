package exports

import (
	"strings"

	"go.laravel.com/web"

	"app/actions"
	"app/atsession"
	"app/models"
)

func Show(r *web.Request) *web.Response {
	document, err := actions.ExportOPML(r, models.CurrentUser(r), atsession.From(r))
	if err != nil {
		return web.Fail(err)
	}
	return web.Attachment("morgenblau.opml", strings.NewReader(document)).WithHeader("Content-Type", "text/x-opml; charset=utf-8")
}
