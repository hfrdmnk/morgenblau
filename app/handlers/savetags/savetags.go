package savetags

import (
	"go.laravel.com/web"

	"app/actions"
	"app/models"
	"app/newsletters"
)

func Index(r *web.Request) *web.Response {
	userID := models.CurrentUser(r).ID
	lists, err := actions.SaveTagLists(r, userID)
	if err != nil {
		return web.Fail(err)
	}
	private, err := newsletters.SaveTags(r, userID)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string][]string{"tags": actions.DistinctTags(append(lists, private)...)}).
		WithHeader("Cache-Control", "private, no-store")
}
