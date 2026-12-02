package articlepreviews

import (
	"go.laravel.com/web"

	"app/actions"
)

type lookup struct {
	URL string `json:"url"`
}

func Show(r *web.Request) *web.Response {
	query, err := r.Query[lookup]()
	if err != nil {
		return web.Fail(err)
	}
	content, err := actions.PreviewArticle(r, query.URL)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]string{"contentHtml": content})
}
