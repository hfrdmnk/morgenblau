package sourcetags

import (
	"go.laravel.com/web"

	"app/actions"
	"app/models"
)

func Index(r *web.Request) *web.Response {
	tags, err := actions.SourceTags(r, models.CurrentUser(r).ID)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string][]string{"tags": tags})
}
