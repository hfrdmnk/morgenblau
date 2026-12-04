package extractions

import (
	"fmt"
	"log/slog"
	"net/http"

	"go.laravel.com/web"

	"app/actions"
	"app/models"
)

func Store(r *web.Request) *web.Response {
	post, err := actions.FindReadablePost(r, models.CurrentUser(r).ID, r.PathValue("slug"))
	if err != nil {
		return web.Fail(err)
	}
	if post == nil {
		return web.Abort(http.StatusNotFound)
	}
	if post.URL == "" || post.ExtractedBody != nil && *post.ExtractedBody != "" {
		return web.Back()
	}
	article, err := actions.ExtractArticle(r, post.URL)
	if err != nil {
		slog.WarnContext(r, "extract article failed", "url", post.URL, "err", err)
		return web.Invalid("article", "Morgenblau couldn’t load the full article. Try again or open the original.")
	}
	if err := actions.StoreExtractedBody(r, post.ID, article); err != nil {
		r.Report(fmt.Errorf("store extracted article for post %d: %w", post.ID, err))
	}
	return web.Back()
}
