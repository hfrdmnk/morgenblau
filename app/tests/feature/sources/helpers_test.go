package sources_test

import (
	"bytes"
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
	curatorDID  = "did:plc:curator"
	publication = "at://did:plc:publisher/site.standard.publication/3pub"
	seededAt    = "2026-01-02T03:04:05Z"
)

func send(t *testing.T, reader *laraveltest.Client, method, path string, body any) *webtest.Response {
	t.Helper()
	return tests.InertiaJSON(t, reader.WithoutRedirects().From("http://localhost/sources"), method, path, body)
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

func seedRecommendations(t *testing.T, client *laraveltest.Client, feedURLs ...string) {
	t.Helper()
	curator := client.Create(factories.User, func(u *models.User) { u.DID = curatorDID })
	items := make([]models.CollectionItem, 0, len(feedURLs))
	for _, feedURL := range feedURLs {
		feed := client.Create(factories.Feed, func(f *models.Feed) { f.FeedURL, f.Kind = feedURL, "rss" })
		client.Create(factories.Subscription.For("user", curator).For("feed", feed), func(s *models.Subscription) { s.Kind = "rss" })
		items = append(items, models.CollectionItem{Kind: "rss", Key: feedURL})
	}
	client.Create(factories.Collection.For("user", curator), func(c *models.Collection) { c.Items = db.NewJSON(items) })
}

func follow(t *testing.T, reader *laraveltest.Client, method, path string, body any) *webtest.Response {
	t.Helper()
	return tests.InertiaJSON(t, reader.From("http://localhost/sources").WithHeader("X-Inertia-Version", tests.AssetVersion(reader, "/sources")), method, path, body)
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
	for _, table := range []string{"feeds", "subscriptions", "saves", "collections", "sync_runs"} {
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
		`CREATE TRIGGER fail_collections BEFORE INSERT OR UPDATE OR DELETE ON collections FOR EACH ROW EXECUTE FUNCTION fail_mirror()`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(client.Context(), statement); err != nil {
			t.Fatal(err)
		}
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
