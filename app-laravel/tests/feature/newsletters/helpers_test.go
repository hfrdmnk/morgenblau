package newsletters_test

import (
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
