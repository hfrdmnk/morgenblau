package library_test

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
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
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			t.Fatal(err)
		}
	}
	request := httptest.NewRequest(method, "http://localhost"+path, bytes.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "text/html, application/xhtml+xml")
	request.Header.Set("X-Inertia", "true")
	request.Header.Set("Referer", "http://localhost/library")
	return reader.WithoutRedirects().Do(request)
}

func errorsOf(res *webtest.Response) map[string][]string {
	if res.Request == nil || !res.Request.HasSession() {
		return map[string][]string{}
	}
	return maps.Collect(res.Request.Session().Errors("default").All())
}

func assertRedirectedBack(t *testing.T, res *webtest.Response) {
	t.Helper()
	if res.Status != http.StatusSeeOther && res.Status != http.StatusFound {
		t.Fatalf("status = %d, want a redirect back; body = %s", res.Status, res.Body)
	}
	if got := res.Header.Get("Location"); got != "http://localhost/library" && got != "/library" {
		t.Fatalf("location = %q, want back to /library", got)
	}
}

func assertNoErrors(t *testing.T, res *webtest.Response) {
	t.Helper()
	assertRedirectedBack(t, res)
	if errs := errorsOf(res); len(errs) > 0 {
		t.Fatalf("errors = %v, want none", errs)
	}
}

func assertError(t *testing.T, res *webtest.Response, key, message string) {
	t.Helper()
	assertRedirectedBack(t, res)
	got := errorsOf(res)[key]
	if len(got) == 0 || (message != "" && got[0] != message) {
		t.Fatalf("errors = %v, want %s: %q", errorsOf(res), key, message)
	}
}

func follow(t *testing.T, reader *laraveltest.Client, method, path string, body any) *webtest.Response {
	t.Helper()
	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	version := reader.WithoutRedirects().WithHeader("X-Inertia", "true").Get("/library").Header.Get("X-Inertia-Version")
	request := httptest.NewRequest(method, "http://localhost"+path, bytes.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "text/html, application/xhtml+xml")
	request.Header.Set("X-Inertia", "true")
	request.Header.Set("X-Inertia-Version", version)
	request.Header.Set("Referer", "http://localhost/library")
	return reader.Do(request)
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
	now := e.client.Now()
	if err := db.Table("newsletter_sources").Insert(ctx, db.Values{
		"id": sourceID, "user_id": e.user.ID, "source_key": "list:" + sourceID, "identity_kind": "list_id",
		"title": "Example Weekly", "created_at": now, "updated_at": now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Table("newsletter_messages").Insert(ctx, db.Values{
		"id": messageID, "user_id": e.user.ID, "source_id": sourceID, "slug": "issue-" + messageID, "dedupe_key": messageID,
		"title": title, "body_text": body, "received_at": savedAt, "created_at": now, "updated_at": now,
	}); err != nil {
		t.Fatal(err)
	}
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
