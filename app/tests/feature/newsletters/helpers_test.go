package newsletters_test

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/models"
	"app/newsletters"
	"app/services"
	"app/tests"
)

const testSecret = "example-inbox-webhook-secret"

var testNow = time.Date(2026, 4, 30, 12, 0, 0, 0, time.UTC)

func newClient(t *testing.T) *laraveltest.Client {
	t.Helper()
	client := tests.New(t)
	setConfig(client, newsletters.Config{Domain: "news.example", WebhookSecret: testSecret})
	client.TravelTo(testNow)
	return client
}

func setConfig(client *laraveltest.Client, cfg newsletters.Config) {
	services.From(client.Context()).Newsletters = cfg
}

func setMaxMessageBytes(client *laraveltest.Client, n int64) {
	services.From(client.Context()).Newsletters.MaxMessageBytes = n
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

func refuseInserts(t *testing.T, client *laraveltest.Client, table string) {
	t.Helper()
	for _, statement := range []string{
		`create function refuse_insert() returns trigger language plpgsql as $$ begin raise exception 'refused'; end $$`,
		`create trigger refuse_insert before insert on ` + table + ` for each row execute function refuse_insert()`,
	} {
		if _, err := db.Exec(client.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
}

type signedIn struct {
	*laraveltest.Client
	user    models.User
	address string
	pds     *tests.PDS
}

func signInReader(t *testing.T, client *laraveltest.Client) signedIn {
	t.Helper()
	reader, user, pds := tests.SignIn(t, client)
	address, err := newsletters.ProvisionAddress(client.Context(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	return signedIn{Client: reader, user: user, address: address, pds: pds}
}

func deliver(t *testing.T, client *laraveltest.Client, address, raw string) models.NewsletterMessage {
	t.Helper()
	form := url.Values{
		"email":    {strings.ReplaceAll(raw, "RECIPIENT", address)},
		"envelope": {`{"rcpt_to":["` + address + `"],"mail_from":"bounce@example.com"}`},
	}
	postWebhook(client, signed(form.Encode(), client.Now(), testSecret), "").AssertNoContent()
	message, err := db.Table("newsletter_messages").OrderByDesc("received_at").OrderByDesc("id").First[models.NewsletterMessage](client.Context())
	if err != nil {
		t.Fatal(err)
	}
	return message
}

func issue(n int) string {
	return "From: Example Weekly <hello@example.com>\r\n" +
		"To: RECIPIENT\r\n" +
		"Subject: Issue " + strconv.Itoa(n) + "\r\n" +
		"Message-ID: <issue-" + strconv.Itoa(n) + "@example.com>\r\n" +
		"List-ID: Example Weekly <weekly.example.com>\r\n" +
		"List-Unsubscribe: <https://weekly.example.com/unsubscribe/reader-token>\r\n" +
		"List-Unsubscribe-Post: List-Unsubscribe=One-Click\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/related; boundary=rel\r\n\r\n" +
		"--rel\r\nContent-Type: text/html; charset=utf-8\r\n\r\n" +
		`<p><a href="https://letters.example.com/issues/42">View this issue on the web</a></p><p>Private issue body</p><img src="https://images.example.com/pixel.png"><img src="cid:logo">` + "\r\n" +
		"--rel\r\nContent-Type: image/png\r\nContent-ID: <logo>\r\nContent-Transfer-Encoding: base64\r\n\r\niVBORw0KGgo=\r\n" +
		"--rel--\r\n"
}
