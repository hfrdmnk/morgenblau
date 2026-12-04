package settings_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/tests"
)

const (
	readerDID   = "did:plc:reader"
	publication = "at://did:plc:publisher/site.standard.publication/3pub"
)

type followed struct {
	feedURL, kind  string
	title, catalog *string
	siteURL        *string
	primary        bool
	tags           []string
}

func follow(client *laraveltest.Client, user models.User, s followed) models.Subscription {
	kind := s.kind
	if kind == "" {
		kind = "rss"
	}
	feed := client.Create(factories.Feed, func(f *models.Feed) {
		f.FeedURL, f.Kind, f.Title, f.SiteURL = s.feedURL, kind, s.catalog, s.siteURL
	})
	return client.Create(factories.Subscription.For("user", user).For("feed", feed), func(sub *models.Subscription) {
		sub.Kind, sub.Title, sub.IsPrimary = kind, s.title, s.primary
		if s.tags != nil {
			sub.Tags = db.NewJSON(s.tags)
		}
	})
}

func visit(t *testing.T, reader *laraveltest.Client, method, path string, body any) *webtest.Response {
	t.Helper()
	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(method, "http://localhost"+path, bytes.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "text/html, application/xhtml+xml")
	request.Header.Set("X-Inertia", "true")
	request.Header.Set("Referer", "http://localhost/settings/export")
	return reader.WithoutRedirects().Do(request)
}

func submit(t *testing.T, reader *laraveltest.Client, path string, body any) *webtest.Response {
	t.Helper()
	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	version := reader.WithoutRedirects().WithHeader("X-Inertia", "true").Get("/settings/import").Header.Get("X-Inertia-Version")
	request := httptest.NewRequest(http.MethodPost, "http://localhost"+path, bytes.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "text/html, application/xhtml+xml")
	request.Header.Set("X-Inertia", "true")
	request.Header.Set("X-Inertia-Version", version)
	request.Header.Set("Referer", "http://localhost/settings/import")
	return reader.Do(request)
}

func reloaded(t *testing.T, client, reader *laraveltest.Client, user models.User) *laraveltest.Client {
	t.Helper()
	fresh, err := model.Find[models.User](client.Context(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	return reader.ActingAs(&fresh)
}

func newClient(t *testing.T) *laraveltest.Client {
	t.Helper()
	return tests.New(t, laraveltest.Env(map[string]string{"APP_URL": "https://app.example.com"}))
}
