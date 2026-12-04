package commands

import (
	laravel "go.laravel.com"
	"go.laravel.com/config"
)

var All = []laravel.Command{
	&WebfeedEval{},
	&SendNewsletter{},
	&CutoverImport{},
}

func RegisterLocal(app *laravel.Registrar) error {
	if app.Config().App.Env == config.Local {
		app.Commands(Verify...)
	}
	return nil
}
