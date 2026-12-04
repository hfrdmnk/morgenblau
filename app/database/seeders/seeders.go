package seeders

import (
	"context"

	laravel "go.laravel.com"

	"app/database/factories"
)

var All = []laravel.Seeder{
	{Name: "database", Run: database},
}

func database(ctx context.Context) error {
	_, err := factories.User.Create(ctx)

	return err
}
