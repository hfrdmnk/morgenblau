package factories

import (
	"go.laravel.com/factory"

	"app/models"
)

var SyncRun = factory.New(func(fake *factory.Faker) models.SyncRun {
	return models.SyncRun{Kind: models.SyncRunSyncUser, StartedAt: fake.Now()}
})
