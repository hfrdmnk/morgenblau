package sources_test

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/lexicon"
	"app/models"
	"app/standardfeed"
	"app/tests"
)

const (
	publication = "at://did:plc:publisher/site.standard.publication/3pub"
	seededAt    = "2026-01-02T03:04:05Z"
)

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
	request.Header.Set("Referer", "http://localhost/sources")
	return reader.WithoutRedirects().Do(request)
}

func seedFeed(t *testing.T, client *laraveltest.Client, user models.User, pds *tests.PDS, rkey, feedURL string, states ...func(*models.Subscription)) models.Subscription {
	t.Helper()
	return seedFeedAt(t, client, user, pds, rkey, feedURL, "https://feeds.example.com", states...)
}

func seedFeedAt(t *testing.T, client *laraveltest.Client, user models.User, pds *tests.PDS, rkey, feedURL, site string, states ...func(*models.Subscription)) models.Subscription {
	t.Helper()
	pds.Put(lexicon.Subscription, rkey, map[string]any{
		"source":    map[string]any{"$type": lexicon.SourceRSS, "feedUrl": feedURL},
		"title":     "Example Feed",
		"createdAt": seededAt,
	})
	var siteURL *string
	if site != "" {
		siteURL = &site
	}
	feed := client.Create(factories.Feed, func(f *models.Feed) { f.FeedURL, f.SiteURL, f.Kind = feedURL, siteURL, "rss" })
	title := "Example Feed"
	created, _ := time.Parse(time.RFC3339, seededAt)
	return client.Create(factories.Subscription.For("user", user).For("feed", feed), append([]func(*models.Subscription){func(s *models.Subscription) {
		s.Rkey, s.AtURI, s.Kind, s.Title, s.CreatedAt = rkey, "at://"+user.DID+"/"+lexicon.Subscription+"/"+rkey, "rss", &title, created
	}}, states...)...)
}

func seedPublication(t *testing.T, client *laraveltest.Client, user models.User, pds *tests.PDS, siteURL *string, states ...func(*models.Subscription)) models.Subscription {
	t.Helper()
	pds.Put(standardfeed.CollectionSubscription, "3std", map[string]any{"publication": publication, "createdAt": seededAt})
	pds.Put(standardfeed.CollectionSubscription, "3dup", map[string]any{"publication": publication, "createdAt": seededAt})
	pds.Put(lexicon.Subscription, "3side", map[string]any{
		"source":    map[string]any{"$type": lexicon.SourceStandard, "publication": publication},
		"title":     "Example Publication",
		"createdAt": seededAt,
	})
	feed := client.Create(factories.Feed, func(f *models.Feed) { f.FeedURL, f.SiteURL, f.Kind = publication, siteURL, "standardfeed" })
	title, sidecar := "Example Publication", "3side"
	created, _ := time.Parse(time.RFC3339, seededAt)
	return client.Create(factories.Subscription.For("user", user).For("feed", feed), append([]func(*models.Subscription){func(s *models.Subscription) {
		s.Rkey, s.AtURI, s.Kind, s.Title, s.SidecarRkey, s.CreatedAt = "3std", "at://"+user.DID+"/"+standardfeed.CollectionSubscription+"/3std", "standardfeed", &title, &sidecar, created
	}}, states...)...)
}

func follow(t *testing.T, reader *laraveltest.Client, method, path string, body any) *webtest.Response {
	t.Helper()
	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(method, "http://localhost"+path, bytes.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "text/html, application/xhtml+xml")
	request.Header.Set("X-Inertia", "true")
	request.Header.Set("X-Inertia-Version", assetVersion(reader))
	request.Header.Set("Referer", "http://localhost/sources")
	return reader.Do(request)
}

func assetVersion(reader *laraveltest.Client) string {
	return reader.WithoutRedirects().WithHeader("X-Inertia", "true").Get("/sources").Header.Get("X-Inertia-Version")
}

func signInWithScopes(t *testing.T, client *laraveltest.Client, pds *tests.PDS, user models.User, granted []string) *laraveltest.Client {
	t.Helper()
	reader := pds.SignIn(t, client, user)
	session, err := model.Query[models.OAuthSession]().Where("user_id", "=", user.ID).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	session.Data.Value.Scopes = granted
	if err := model.Save(client.Context(), &session); err != nil {
		t.Fatal(err)
	}
	return reader
}

func snapshot(t *testing.T, client *laraveltest.Client) string {
	t.Helper()
	var out bytes.Buffer
	for _, table := range []string{"feeds", "subscriptions", "saves", "sync_runs"} {
		rows, err := db.Select[string](client.Context(), `SELECT COALESCE(json_agg(t ORDER BY t::text)::text, '[]') FROM `+table+` t`)
		if err != nil {
			t.Fatal(err)
		}
		out.WriteString(table + rows[0] + "\n")
	}
	return out.String()
}

func failMirrors(t *testing.T, client *laraveltest.Client) {
	t.Helper()
	statements := []string{
		`CREATE FUNCTION fail_mirror() RETURNS trigger AS $$ BEGIN RAISE EXCEPTION 'mirror down'; END $$ LANGUAGE plpgsql`,
		`CREATE TRIGGER fail_feeds BEFORE INSERT OR UPDATE OR DELETE ON feeds FOR EACH ROW EXECUTE FUNCTION fail_mirror()`,
		`CREATE TRIGGER fail_subscriptions BEFORE INSERT OR UPDATE OR DELETE ON subscriptions FOR EACH ROW EXECUTE FUNCTION fail_mirror()`,
		`CREATE TRIGGER fail_saves BEFORE INSERT OR UPDATE OR DELETE ON saves FOR EACH ROW EXECUTE FUNCTION fail_mirror()`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(client.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
}

func errorsOf(res *webtest.Response) map[string][]string {
	if res.Request == nil || !res.Request.HasSession() {
		return map[string][]string{}
	}
	return maps.Collect(res.Request.Session().Errors("default").All())
}

func assertError(t *testing.T, res *webtest.Response, key, message string) {
	t.Helper()
	assertRedirectedBack(t, res)
	got := errorsOf(res)[key]
	if len(got) == 0 || (message != "" && got[0] != message) {
		t.Fatalf("errors = %v, want %s: %q", errorsOf(res), key, message)
	}
}

func assertNoErrors(t *testing.T, res *webtest.Response) {
	t.Helper()
	assertRedirectedBack(t, res)
	if errs := errorsOf(res); len(errs) > 0 {
		t.Fatalf("errors = %v, want none", errs)
	}
}

func assertRedirectedBack(t *testing.T, res *webtest.Response) {
	t.Helper()
	if res.Status != http.StatusSeeOther && res.Status != http.StatusFound {
		t.Fatalf("status = %d, want a redirect back; body = %s", res.Status, res.Body)
	}
}

func subscriptionOf(t *testing.T, client *laraveltest.Client, user models.User) models.Subscription {
	t.Helper()
	sub, err := model.Query[models.Subscription]().Where("user_id", "=", user.ID).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	return sub
}
