package newsletters_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/str"

	"app/database/factories"
	"app/models"
	"app/newsletters"
	"app/services"
	"app/tests"
)

const testSecret = "example-inbox-webhook-secret"

var testNow = time.Date(2026, 4, 30, 12, 0, 0, 0, time.UTC)

func newClient(t *testing.T) (*laraveltest.Client, context.Context) {
	t.Helper()
	client := tests.New(t)
	services.From(client.Context()).Newsletters = newsletters.Config{Domain: "news.example", WebhookSecret: testSecret}
	client.TravelTo(testNow)
	return client, client.Context()
}

func newReader(t *testing.T, client *laraveltest.Client) (models.User, string) {
	t.Helper()
	user := client.Create(factories.User)
	address, err := newsletters.ProvisionAddress(client.Context(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	return user, address
}

func deliver(t *testing.T, ctx context.Context, raw string, addresses ...string) {
	t.Helper()
	if err := newsletters.Deliver(ctx, "bounce@example.com", []byte(raw), addresses...); err != nil {
		t.Fatal(err)
	}
}

func issue(from, subject, body string, headers ...string) string {
	raw := "From: " + from + "\r\nSubject: " + subject + "\r\nMessage-ID: <" + subject + "@example.com>\r\n"
	for _, header := range headers {
		raw += header + "\r\n"
	}
	return raw + "Content-Type: text/plain; charset=utf-8\r\n\r\n" + body + "\r\n"
}

func onlySource(t *testing.T, ctx context.Context, userID int64) newsletters.Source {
	t.Helper()
	groups, err := newsletters.ListSources(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups.Active)+len(groups.Stopped) != 1 {
		t.Fatalf("sources = %+v, want exactly one", groups)
	}
	if len(groups.Active) == 1 {
		return groups.Active[0]
	}
	return groups.Stopped[0]
}

func sourceEntries(t *testing.T, ctx context.Context, userID int64, sourceID string) []newsletters.Entry {
	t.Helper()
	entries, err := newsletters.SourceEntries(ctx, userID, sourceID)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func count(t *testing.T, ctx context.Context, table string) int {
	t.Helper()
	n, err := db.Table(table).Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func seedSource(t *testing.T, ctx context.Context, userID int64, title, status string) string {
	t.Helper()
	exists, err := db.Table("newsletter_addresses").WhereEq("user_id", userID).Exists(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !exists {
		if err := model.Create(ctx, &models.NewsletterAddress{UserID: userID, LocalPart: "seed-" + strings.ToLower(str.Random(10))}); err != nil {
			t.Fatal(err)
		}
	}
	identity := title + "@example.com"
	source := models.NewsletterSource{
		UserID: userID, SourceKey: "from:" + identity, IdentityKind: models.NewsletterIdentityFrom, IdentityValue: &identity,
		Title: title, SenderAddress: "sender@example.com", Status: status,
	}
	if err := model.Create(ctx, &source); err != nil {
		t.Fatal(err)
	}
	return source.ID
}

func seedMessage(t *testing.T, ctx context.Context, userID int64, sourceID, title string, receivedAt time.Time) string {
	t.Helper()
	blocked, remote, text := "<p>blocked</p>", "<p>remote</p>", "body"
	id := str.ULID()
	message := models.NewsletterMessage{
		ID: id, UserID: userID, SourceID: sourceID, Slug: strings.ToLower(id), DedupeKey: "dedupe-" + id, Title: &title,
		SenderAddress: "sender@example.com", ReceivedAt: receivedAt, BodyHTMLBlocked: &blocked, BodyHTMLRemote: &remote,
		BodyText: &text, HasBlockedRemoteImages: true,
	}
	if err := model.Create(ctx, &message); err != nil {
		t.Fatal(err)
	}
	return id
}
