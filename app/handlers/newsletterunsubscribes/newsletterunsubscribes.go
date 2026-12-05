package newsletterunsubscribes

import (
	"errors"

	"go.laravel.com/web"

	"app/models"
	"app/newsletters"
	"app/services"
)

func Store(r *web.Request) *web.Response {
	err := newsletters.Unsubscribe(r, models.CurrentUser(r).ID, r.PathValue("id"), services.From(r).SafeHTTP())
	switch {
	case errors.Is(err, newsletters.ErrUnsubscribeUnsupported):
		return web.Invalid("unsubscribe", "This newsletter doesn’t offer one-click unsubscribe.")
	case errors.Is(err, newsletters.ErrUnsubscribeRefused):
		return web.Invalid("unsubscribe", "The newsletter didn’t confirm the unsubscribe, so nothing was changed.")
	case err != nil:
		return web.Fail(err)
	}
	return web.RedirectRoute("sources.index")
}
