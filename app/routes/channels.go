package routes

import (
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/models"
)

func Channels(channel *routing.Channels) {
	channel.Private("example-channel", func(r *web.Request, user *models.User) (bool, error) {
		return true, nil
	})
}
