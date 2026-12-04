package sourcepreviews

import (
	"go.laravel.com/web"

	"app/actions"
)

type lookup struct {
	FeedURL     string `json:"feedUrl"`
	Publication string `json:"publication"`
}

func Index(r *web.Request) *web.Response {
	query, err := r.Query[lookup]()
	if err != nil {
		return web.Fail(err)
	}
	posts, err := actions.Preview(r, query.FeedURL, query.Publication)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string][]actions.PreviewPost{"items": posts})
}
