package exports

import (
	"errors"
	"strings"

	"go.laravel.com/web"

	"app/actions"
	"app/atsession"
)

func Show(r *web.Request) *web.Response {
	document, err := actions.ExportOPML(r, atsession.From(r))
	var failure *actions.Failure
	if errors.As(err, &failure) {
		return web.JSON(map[string]string{"code": failure.Code, "message": failure.Message}).WithStatus(failure.Status)
	}
	if err != nil {
		return web.Fail(err)
	}
	return web.Attachment("morgenblau.opml", strings.NewReader(document)).WithHeader("Content-Type", "text/x-opml; charset=utf-8")
}
