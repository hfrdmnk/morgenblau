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
	client.Create(factories.NewsletterAddress, func(a *models.NewsletterAddress) { a.UserID, a.LocalPart = reader.ID, "quiet-otter-42" })
	source := client.Create(factories.NewsletterSource, func(s *models.NewsletterSource) {
		s.UserID, s.SourceKey, s.IdentityKind, s.Title = reader.ID, "list:weekly.example.com", models.NewsletterIdentityListID, "Example Weekly"
	})
	if len(source.ID) != 26 || source.Status != models.NewsletterActive {
		t.Fatalf("source = %+v, want a ULID and active status", source)
	}
	client.Create(factories.NewsletterReceipt, func(r *models.NewsletterReceipt) {
		r.UserID, r.EnvelopeFrom, r.Recipient, r.RecipientLocalPart = reader.ID, "bounce@weekly.example.com", "quiet-otter-42@newsletter.localhost", "quiet-otter-42"
		r.ReceivedAt, r.RawMIME, r.ReservedBytes = now, []byte("Subject: hi\r\n\r\nbody"), 20
	})
	message := client.Create(factories.NewsletterMessage, func(m *models.NewsletterMessage) {
		m.UserID, m.SourceID, m.Slug, m.DedupeKey, m.ReceivedAt = reader.ID, source.ID, "nlslug000001", "msg-1", now
	})
	asset := client.Create(factories.NewsletterInlineAsset, func(a *models.NewsletterInlineAsset) {
		a.UserID, a.MessageID, a.ContentID, a.MediaType, a.Data, a.ContentHash = reader.ID, message.ID, "logo", "image/png", []byte{0x89, 'P'}, "abc"
	})
	foundAsset, err := model.Find[models.NewsletterInlineAsset](ctx, asset.ID)
	must(err)
	if string(foundAsset.Data) != string(asset.Data) {
		t.Fatalf("asset data = %v", foundAsset.Data)
	}
	client.Create(factories.NewsletterSave, func(s *models.NewsletterSave) { s.UserID, s.MessageID = reader.ID, message.ID })
	client.Create(factories.EntryOpen, func(o *models.EntryOpen) { o.UserID, o.NewsletterMessageID, o.OpenedAt = reader.ID, &message.ID, now })
	client.Create(factories.EntryOpen, func(o *models.EntryOpen) { o.UserID, o.FeedEntryID, o.OpenedAt = reader.ID, &entry.ID, now })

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
