package factories

import (
	"go.laravel.com/db"
	"go.laravel.com/factory"

	"app/lexicon"
	"app/models"
)

var Feed = factory.New(func(fake *factory.Faker) models.Feed {
	title := fake.Company()
	site := "https://" + fake.Unique().Slug() + ".example.com"

	return models.Feed{
		FeedURL: site + "/feed.xml",
		SiteURL: &site,
		Title:   &title,
	}
})

var FeedEntry = factory.New(func(fake *factory.Faker) models.FeedEntry {
	title := fake.Sentence()
	slug := fake.Unique().Alphanumeric(12)
	published := fake.Now()

	return models.FeedEntry{
		GUID:        "https://example.com/posts/" + slug,
		Slug:        slug,
		URL:         "https://example.com/posts/" + slug,
		Title:       &title,
		ContentType: "article",
		PublishedAt: &published,
		FetchedAt:   published,
	}
}).For(Feed, "feed")

var Subscription = factory.New(func(fake *factory.Faker) models.Subscription {
	rkey := fake.Unique().Alphanumeric(13)

	return models.Subscription{
		Rkey:  rkey,
		AtURI: "at://did:plc:reader/" + lexicon.Subscription + "/" + rkey,
	}
}).For(User, "user").For(Feed, "feed")

var Collection = factory.New(func(fake *factory.Faker) models.Collection {
	return models.Collection{
		Rkey:  lexicon.OwnCollection,
		AtURI: "at://did:plc:curator/" + lexicon.Collection + "/" + lexicon.OwnCollection,
		CID:   "bafyrei" + fake.Unique().Alphanumeric(20),
		Items: db.NewJSON([]models.CollectionItem{}),
	}
}).For(User, "user")

var Save = factory.New(func(fake *factory.Faker) models.Save {
	rkey := fake.Unique().Alphanumeric(13)

	return models.Save{
		Rkey:    rkey,
		AtURI:   "at://did:plc:reader/" + lexicon.Save + "/" + rkey,
		ItemURL: "https://example.com/saved/" + rkey,
	}
}).For(User, "user")

var EntryOpen = factory.New(func(fake *factory.Faker) models.EntryOpen {
	return models.EntryOpen{OpenedAt: fake.Now()}
})
