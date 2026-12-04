package factories

import (
	"go.laravel.com/factory"

	"app/models"
)

var User = factory.New(func(fake *factory.Faker) models.User {
	handle := fake.Unique().UserName() + ".example"

	return models.User{
		DID:    "did:plc:" + fake.Unique().Alphanumeric(24),
		Handle: &handle,
	}
})
