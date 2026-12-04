package library_test

import (
	"encoding/json"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/eventtest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/str"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/events"
	"app/lexicon"
	"app/models"
	"app/newsletters"
	"app/services"
	"app/tests"
)

type env struct {
	client *laraveltest.Client
	reader *laraveltest.Client
	user   models.User
	pds    *tests.PDS
	events *eventtest.Fake
}

func signIn(t *testing.T) env {
	t.Helper()
	client := tests.New(t)
	dispatched := eventtest.New(client, eventtest.Only(events.ReaderNeedsSync{}))
	reader, user, pds := tests.SignIn(t, client)
	return env{client: client, reader: reader, user: user, pds: pds, events: dispatched}
}

func send(t *testing.T, reader *laraveltest.Client, method, path string, body any) *webtest.Response {
	t.Helper()
	return tests.InertiaJSON(t, reader.WithoutRedirects().From("http://localhost/library"), method, path, body)
}

func follow(t *testing.T, reader *laraveltest.Client, method, path string, body any) *webtest.Response {
	t.Helper()
	return tests.InertiaJSON(t, reader.From("http://localhost/library").WithHeader("X-Inertia-Version", tests.AssetVersion(reader, "/library")), method, path, body)
}

func at(value string) time.Time {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		panic(err)
	}
	return parsed
}

func seedSave(t *testing.T, e env, rkey, itemURL string, states ...func(*models.Save)) models.Save {
	t.Helper()
	record := map[string]any{"$type": lexicon.Save, "itemUrl": itemURL, "createdAt": "2026-10-01T00:00:00Z"}
	e.pds.Put(lexicon.Save, rkey, record)
	return e.client.Create(factories.Save.For("user", e.user), append([]func(*models.Save){func(s *models.Save) {
		s.Rkey, s.AtURI, s.ItemURL, s.CreatedAt = rkey, "at://"+e.user.DID+"/"+lexicon.Save+"/"+rkey, itemURL, at("2026-10-01T00:00:00Z")
	}}, states...)...)
}

func saveRow(t *testing.T, e env, rkey string) map[string]any {
	t.Helper()
	rows, err := db.Select[string](e.client.Context(), `SELECT row_to_json(s)::text FROM saves s WHERE user_id = ? AND rkey = ?`, e.user.ID, rkey)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) == 0 {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(rows[0]), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func newsletterSave(t *testing.T, e env, title, body string, savedAt time.Time, tags ...string) string {
	t.Helper()
	ctx := e.client.Context()
	services.From(ctx).Newsletters = newsletters.Config{Domain: "news.example", WebhookSecret: "example-inbox-webhook-secret"}
	if _, err := newsletters.ProvisionAddress(ctx, e.user.ID); err != nil {
		t.Fatal(err)
	}
	sourceID, messageID := str.ULID(), str.ULID()
	source := e.client.Create(factories.NewsletterSource, func(s *models.NewsletterSource) {
		s.ID, s.UserID, s.SourceKey, s.Title = sourceID, e.user.ID, "list:"+sourceID, "Example Weekly"
	})
	e.client.Create(factories.NewsletterMessage.State(factories.InSource(source)), func(m *models.NewsletterMessage) {
		m.ID, m.Slug, m.DedupeKey, m.Title, m.BodyText, m.ReceivedAt = messageID, "issue-"+messageID, messageID, &title, &body, savedAt
	})
	saveID, err := newsletters.SaveMessage(ctx, e.user.ID, messageID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Table("newsletter_saves").WhereEq("id", saveID).Update(ctx, db.Values{"created_at": savedAt, "tags": db.NewJSON(tags)}); err != nil {
		t.Fatal(err)
	}
	return saveID
}

func repairs(e env) int {
	count := 0
	for _, dispatched := range e.events.Dispatched[events.ReaderNeedsSync]() {
		if dispatched.Trigger == events.SyncRepair {
			count++
		}
	}
	return count
}
