package settings_test

import (
	"net/http"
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
	return tests.InertiaJSON(t, reader.WithoutRedirects().From("http://localhost/settings/export"), method, path, body)
}

func submit(t *testing.T, reader *laraveltest.Client, path string, body any) *webtest.Response {
	t.Helper()
	return tests.InertiaJSON(t, reader.From("http://localhost/settings/import").WithHeader("X-Inertia-Version", tests.AssetVersion(reader, "/settings/import")), http.MethodPost, path, body)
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
