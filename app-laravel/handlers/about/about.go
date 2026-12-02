package about

import "go.laravel.com/web"

func Show(*web.Request) *web.Response {
	return web.View("about", nil)
}
