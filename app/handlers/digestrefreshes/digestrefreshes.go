package digestrefreshes

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/actions"
	"app/events"
	"app/models"
)

func Store(r *web.Request) *web.Response {
	if _, err := actions.StartReaderSync(r, models.CurrentUser(r).ID, events.SyncManual); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", "Refreshing your sources")
	return web.Back()
}
