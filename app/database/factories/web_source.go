package factories

import (
	"encoding/json/jsontext"

	"go.laravel.com/db"
	"go.laravel.com/factory"

	"app/models"
)

var WebSource = factory.New(func(fake *factory.Faker) models.WebSource {
	id := fake.Unique().Slug()
	now := fake.Now()

	return models.WebSource{
		ID:           id,
		ListingKey:   id + ".example.com/",
		ListingURL:   "https://" + id + ".example.com/",
		SiteURL:      "https://" + id + ".example.com/",
		Recipe:       db.NewJSON(jsontext.Value(`{}`)),
		Health:       models.WebSourceOK,
		SetupAt:      now,
		SetupHealth:  models.WebSourceOK,
		SetupTriedAt: now,
	}
})

var WebSourceItem = factory.New(func(fake *factory.Faker) models.WebSourceItem {
	return models.WebSourceItem{
		URL:         "https://example.com/posts/" + fake.Unique().Slug(),
		Title:       fake.Sentence(),
		FirstSeenAt: fake.Now(),
	}
})

var WebSourceRepair = factory.New(func(fake *factory.Faker) models.WebSourceRepair {
	return models.WebSourceRepair{AttemptedAt: fake.Now(), Cause: "detector", Outcome: "unresolved"}
})

var WebModelSpend = factory.New(func(fake *factory.Faker) models.WebModelSpend {
	return models.WebModelSpend{SpentAt: fake.Now(), Kind: "setup", USD: fake.Float(0.0001, 0.01)}
})
