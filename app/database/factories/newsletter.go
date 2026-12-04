package factories

import (
	"strings"

	"go.laravel.com/factory"
	"go.laravel.com/str"

	"app/models"
)

var NewsletterAddress = factory.New(func(fake *factory.Faker) models.NewsletterAddress {
	return models.NewsletterAddress{LocalPart: "seed-" + strings.ToLower(fake.Unique().Alphanumeric(10))}
})

var NewsletterSource = factory.New(func(fake *factory.Faker) models.NewsletterSource {
	return models.NewsletterSource{
		SourceKey:    "list:" + fake.Unique().Slug() + ".example.com",
		IdentityKind: models.NewsletterIdentityListID,
		Title:        fake.Company(),
	}
})

func FromSender(address string) func(*factory.Faker, *models.NewsletterSource) {
	return func(_ *factory.Faker, source *models.NewsletterSource) {
		source.SourceKey, source.IdentityKind, source.IdentityValue, source.SenderAddress = "from:"+address, models.NewsletterIdentityFrom, &address, address
	}
}

var NewsletterMessage = factory.New(func(fake *factory.Faker) models.NewsletterMessage {
	id := str.ULID()

	return models.NewsletterMessage{
		ID:         id,
		Slug:       strings.ToLower(id),
		DedupeKey:  "dedupe-" + id,
		ReceivedAt: fake.Now(),
	}
})

func InSource(source models.NewsletterSource) func(*factory.Faker, *models.NewsletterMessage) {
	return func(_ *factory.Faker, message *models.NewsletterMessage) {
		message.UserID, message.SourceID = source.UserID, source.ID
	}
}

var NewsletterReceipt = factory.New(func(fake *factory.Faker) models.NewsletterReceipt {
	raw := []byte("Subject: " + fake.Sentence() + "\r\n\r\n" + fake.Paragraph())

	return models.NewsletterReceipt{
		EnvelopeFrom:  "bounce@" + fake.Unique().Slug() + ".example.com",
		ReceivedAt:    fake.Now(),
		RawMIME:       raw,
		ReservedBytes: int64(len(raw)),
	}
})

var NewsletterInlineAsset = factory.New(func(fake *factory.Faker) models.NewsletterInlineAsset {
	return models.NewsletterInlineAsset{
		ContentID:   fake.Word(),
		MediaType:   "image/png",
		Data:        []byte("\x89PNG"),
		ContentHash: fake.Alphanumeric(16),
	}
})

var NewsletterSave = factory.New(func(*factory.Faker) models.NewsletterSave {
	return models.NewsletterSave{}
})
