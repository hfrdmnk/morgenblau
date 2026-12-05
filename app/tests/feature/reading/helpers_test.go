package reading_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/safehttp"
	"app/services"
	"app/tests"
)

var testNow = time.Date(2026, 7, 10, 12, 0, 0, 0, time.UTC)

func signedIn(t *testing.T) (*laraveltest.Client, *laraveltest.Client, models.User) {
	t.Helper()
	return signedInAt(t, testNow)
}

func signedInAt(t *testing.T, now time.Time) (*laraveltest.Client, *laraveltest.Client, models.User) {
	t.Helper()
	client := tests.New(t)
	client.TravelTo(now)
	reader, user, _ := tests.SignIn(t, client)
	return client, reader, user
}

func follow(client *laraveltest.Client, user models.User, rkey string, feed func(*models.Feed), sub ...func(*models.Subscription)) models.Subscription {
	created := client.Create(factories.Feed, func(f *models.Feed) {
		f.FeedURL = "https://" + rkey + ".example.com/feed.xml"
		f.SiteURL = new("https://" + rkey + ".example.com")
		if feed != nil {
			feed(f)
		}
	})
	return client.Create(factories.Subscription.For("user", user).For("feed", created), append([]func(*models.Subscription){func(s *models.Subscription) {
		s.Rkey, s.Kind = rkey, "rss"
	}}, sub...)...)
}

func post(client *laraveltest.Client, sub models.Subscription, slug string, published time.Time, states ...func(*models.FeedEntry)) models.FeedEntry {
	feed, err := model.Find[models.Feed](client.Context(), sub.FeedID)
	if err != nil {
		panic(err)
	}
	return client.Create(factories.FeedEntry.For("feed", feed), append([]func(*models.FeedEntry){func(e *models.FeedEntry) {
		e.Slug, e.GUID, e.URL = slug, "https://example.com/posts/"+slug, "https://"+sub.Rkey+".example.com/posts/"+slug
		e.Title = new("Post " + slug)
		e.ContentType = "blogpost"
		e.PublishedAt, e.FetchedAt = &published, published
	}}, states...)...)
}

func newsletter(t *testing.T, client *laraveltest.Client, user models.User, title, status string, states ...func(*models.NewsletterSource)) models.NewsletterSource {
	t.Helper()
	exists, err := db.Table("newsletter_addresses").WhereEq("user_id", user.ID).Exists(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !exists {
		client.Create(factories.NewsletterAddress, func(a *models.NewsletterAddress) { a.UserID = user.ID })
	}
	identity := strings.ToLower(strings.ReplaceAll(title, " ", ".")) + "@letters.example.com"
	return client.Create(factories.NewsletterSource.State(factories.FromSender(identity)), append([]func(*models.NewsletterSource){func(s *models.NewsletterSource) {
		s.UserID, s.Title, s.Status = user.ID, title, status
	}}, states...)...)
}

func issue(t *testing.T, client *laraveltest.Client, source models.NewsletterSource, title string, receivedAt time.Time) models.NewsletterMessage {
	t.Helper()
	blocked, remote, text := "<p>"+title+" body</p>", "<p>"+title+" body with images</p>", title+" body"
	return client.Create(factories.NewsletterMessage.State(factories.InSource(source)), func(m *models.NewsletterMessage) {
		m.Title, m.SenderAddress, m.ReceivedAt = &title, source.SenderAddress, receivedAt
		m.BodyHTMLBlocked, m.BodyHTMLRemote, m.BodyText = &blocked, &remote, &text
	})
}

func inZone(reader *laraveltest.Client, zone string) *laraveltest.Client {
	return reader.WithHeader("X-Timezone", zone)
}

func deferred[T any](t *testing.T, res *webtest.Response, component, prop string) T {
	t.Helper()
	res.AssertOK().AssertInertia(component).AssertDeferred(prop)
	if got := res.Header.Get("Cache-Control"); !strings.Contains(got, "no-store") || !strings.Contains(got, "private") {
		t.Errorf("Cache-Control = %q, want private, no-store", got)
	}
	return res.LoadDeferredProps().Prop[T](prop)
}

func digestOf(t *testing.T, reader *laraveltest.Client, path string) map[string]any {
	t.Helper()
	return deferred[map[string]any](t, reader.Get(path), "Digest/Index", "digest")
}

func entriesOf(value any) []map[string]any {
	list, _ := value.([]any)
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		out = append(out, item.(map[string]any))
	}
	return out
}

func slugsOf(value any) []string {
	var out []string
	for _, entry := range entriesOf(value) {
		out = append(out, entry["entrySlug"].(string))
	}
	return out
}

func at(value string) time.Time {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		panic(err)
	}
	return parsed
}

func upstream(t *testing.T, client *laraveltest.Client, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	parsed, _ := url.Parse(server.URL)
	port, _ := strconv.Atoi(parsed.Port())
	services.From(client.Context()).SafeClient = safehttp.NewClient(10*time.Second, 5, safehttp.WithAllowLoopbackPorts(port))
	return server
}
