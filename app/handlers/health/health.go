package health

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/web"
)

func Show(r *web.Request) *web.Response {
	ctx, cancel := context.WithTimeout(r, time.Second)
	defer cancel()
	if _, err := db.Exec(ctx, "SELECT 1"); err != nil {
		slog.ErrorContext(r, "health: database ping failed", "err", err)
		return web.JSON(map[string]string{"status": "down"}).WithStatus(http.StatusServiceUnavailable)
	}
	return web.JSON(map[string]string{"status": "up"})
}
