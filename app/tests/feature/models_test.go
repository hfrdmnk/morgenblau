package feature_test

import (
	"encoding/json"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/factory"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestEveryModelRoundTripsThroughTheSchema(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	now := time.Date(2026, 12, 2, 9, 30, 0, 0, time.UTC)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	sub := client.Create(factories.Subscription)
	if len(sub.Tags.V) != 0 || sub.IsPrimary || sub.Kind != "rss" {
		t.Fatalf("subscription defaults = %+v", sub)
	}

	entry := client.Create(factories.FeedEntry.For("feed", sub.Feed))
	entry.Metadata = new(db.NewJSON(map[string]any{"youtube": map[string]any{"videoId": "abc"}}))
	must(model.Save(ctx, &entry))
	reread, err := model.Query[models.FeedEntry]().Where("slug", "=", entry.Slug).First(ctx)
	must(err)
	if reread.Metadata == nil || reread.Metadata.V["youtube"] == nil || reread.FeedID != sub.FeedID {
		t.Fatalf("entry = %+v", reread)
	}

	undated := client.Create(factories.FeedEntry.For("feed", sub.Feed).State(func(_ *factory.Faker, e *models.FeedEntry) { e.PublishedAt = nil }))
	if undated.PublishedAt != nil {
		t.Fatal("an undated entry must keep a NULL published_at")
	}

	text := "hello"
	must(model.Create(ctx, &models.VideoTranscript{ID: entry.ID, VideoID: "abc", Status: models.TranscriptReady, Transcript: &text, CheckedAt: now}))
	transcript, err := model.Find[models.VideoTranscript](ctx, entry.ID)
	must(err)
	if transcript.Transcript == nil || *transcript.Transcript != text {
		t.Fatalf("transcript = %+v", transcript)
	}

	save := client.Create(factories.Save.For("user", sub.User).State(func(_ *factory.Faker, s *models.Save) { s.Tags = db.NewJSON([]string{"later", "go"}) }))
	if got := save.Tags.V; len(got) != 2 || got[1] != "go" {
		t.Fatalf("save tags = %v", got)
	}

	reader := sub.User
	must(model.Create(ctx, &models.NewsletterAddress{UserID: reader.ID, LocalPart: "quiet-otter-42"}))
	source := models.NewsletterSource{UserID: reader.ID, SourceKey: "list:weekly.example.com", IdentityKind: models.NewsletterIdentityListID, Title: "Example Weekly"}
	must(model.Create(ctx, &source))
	if len(source.ID) != 26 || source.Status != models.NewsletterActive {
		t.Fatalf("source = %+v, want a ULID and active status", source)
	}
	receipt := models.NewsletterReceipt{UserID: reader.ID, EnvelopeFrom: "bounce@weekly.example.com", Recipient: "quiet-otter-42@newsletter.localhost", RecipientLocalPart: "quiet-otter-42", ReceivedAt: now, RawMIME: []byte("Subject: hi\r\n\r\nbody"), ReservedBytes: 20}
	must(model.Create(ctx, &receipt))
	message := models.NewsletterMessage{UserID: reader.ID, SourceID: source.ID, Slug: "nlslug000001", DedupeKey: "msg-1", ReceivedAt: now}
	must(model.Create(ctx, &message))
	asset := models.NewsletterInlineAsset{UserID: reader.ID, MessageID: message.ID, ContentID: "logo", MediaType: "image/png", Data: []byte{0x89, 'P'}, ContentHash: "abc"}
	must(model.Create(ctx, &asset))
	foundAsset, err := model.Find[models.NewsletterInlineAsset](ctx, asset.ID)
	must(err)
	if string(foundAsset.Data) != string(asset.Data) {
		t.Fatalf("asset data = %v", foundAsset.Data)
	}
	must(model.Create(ctx, &models.NewsletterSave{UserID: reader.ID, MessageID: message.ID}))
	must(model.Create(ctx, &models.EntryOpen{UserID: reader.ID, NewsletterMessageID: &message.ID, OpenedAt: now}))
	must(model.Create(ctx, &models.EntryOpen{UserID: reader.ID, FeedEntryID: &entry.ID, OpenedAt: now}))

	stranger := client.Create(factories.User)
	if err := model.Create(ctx, &models.NewsletterSave{UserID: stranger.ID, MessageID: message.ID}); err == nil {
		t.Fatal("another reader saved someone else's newsletter message; the composite owner key must refuse it")
	}

	web := models.WebSource{
		ID: "ws_example", ListingKey: "example.com/blog", ListingURL: "https://example.com/blog", SiteURL: "https://example.com",
		Recipe: db.NewJSON(json.RawMessage(`{"item":"article"}`)), Health: models.WebSourceOK, SetupHealth: models.WebSourceOK,
		CreatedByUserID: reader.ID, SetupAt: now, SetupTriedAt: now,
	}
	must(model.Create(ctx, &web))
	must(model.Create(ctx, &models.WebSourceAlias{ID: "example.com/writing", WebSourceID: web.ID}))
	must(model.Create(ctx, &models.WebSourceItem{WebSourceID: web.ID, URL: "https://example.com/blog/one", Title: "One", FirstSeenAt: now, Position: 0}))
	must(model.Create(ctx, &models.WebSourcePoll{WebSourceID: web.ID, PolledAt: now, ItemCount: 1, URLs: db.NewJSON([]string{"https://example.com/blog/one"}), Titles: db.NewJSON([]string{"One"}), URLTemplate: "/blog/{slug}"}))
	must(model.Create(ctx, &models.WebSourceRepair{WebSourceID: web.ID, AttemptedAt: now, Cause: "detector", Outcome: "accepted", USD: 0.25}))
	must(model.Create(ctx, &models.WebModelSpend{SpentAt: now, Kind: "setup", USD: 0.5}))
	foundWeb, err := model.Find[models.WebSource](ctx, web.ID)
	must(err)
	if string(foundWeb.Recipe.V) != `{"item": "article"}` && string(foundWeb.Recipe.V) != `{"item":"article"}` {
		t.Fatalf("recipe = %s", foundWeb.Recipe.V)
	}

	must(model.Delete(ctx, &entry))
	client.AssertDatabaseMissing("entry_opens", db.Values{"feed_entry_id": entry.ID})
}
