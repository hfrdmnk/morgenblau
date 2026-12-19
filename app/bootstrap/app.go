package bootstrap

import (
	"net/http"
	"slices"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/inertia"
	"go.laravel.com/middleware"
	"go.laravel.com/web"

	"app/commands"
	"app/database/migrations"
	"app/database/schema"
	"app/database/seeders"
	"app/jobs"
	"app/listeners"
	"app/mails"
	"app/models"
	"app/origin"
	"app/pds"
	"app/readers"
	"app/resources"
	"app/routes"
	"app/services"
)

func Options() laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{
			Web:    routes.Web,
			Bare:   routes.Bare,
			Health: "/up",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			if origin.Guarded(cfg.App.Env) {
				m.Global.Prepend(origin.Cloudflare{})
			}
			m.Replace(middleware.HandleCORS{
				Paths:          []string{"user/*/following.json", "user/*/following.opml", "user/*/recommendations.opml", "oauth-client-metadata.json", "oauth-import-client-metadata.json", "oauth-jwks.json", "feed/*", "web/*"},
				AllowedOrigins: []string{"*"},
				AllowedMethods: []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodOptions, http.MethodPatch},
				AllowedHeaders: []string{"Accept", "Authorization", "Content-Type", "X-CSRF-Token"},
			})
			m.Web.Append(auth.Session[models.User]{})
			m.Web.Append(readers.Resume{})

			m.Web.Append(inertia.Middleware{
				Share:     share,
				ErrorPage: "Error",
			})
		},
		Configure: configure,
		Views:     resources.Views,

		Drivers:    []db.Driver{postgres.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,
		Seeders:    seeders.All,

		Commands:  commands.All,
		Register:  register,
		Schedule:  commands.Schedule,
		Listeners: listeners.All,
		Jobs:      append(slices.Clone(jobs.All), pds.MoveToPrivate{}),

		Services: laravel.BuildServices(services.New),
	}
}

func configure(cfg *config.Config, _ *config.Env) {
	cfg.Session.Lifetime = 30 * 24 * time.Hour
}

func register(app *laravel.Registrar) error {
	env := app.Env()
	app.Mailer("smtp", mails.SMTP{
		Host:     env.String("MAIL_HOST", ""),
		Port:     env.Int("MAIL_PORT", 587),
		Username: env.String("MAIL_USERNAME", ""),
		Password: env.String("MAIL_PASSWORD", ""),
	})
	return commands.RegisterLocal(app)
}

func share(r *web.Request) (inertia.Props, error) {
	return inertia.Props{
		"name":            config.From(r).App.Name,
		"status":          r.Session().Get("status"),
		"auth.user":       readers.SharedProfile(r),
		"publicFollowing": readers.SharedPublicFollowing(r),
		"storage":         readers.SharedStorage(r),
	}, nil
}
