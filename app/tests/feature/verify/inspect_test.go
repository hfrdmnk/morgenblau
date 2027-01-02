package verify_test

import (
	"encoding/json"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"app/commands"
	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestVerifyCommandsExistOnlyInTheLocalEnvironment(t *testing.T) {
	local := tests.New(t, laraveltest.Env(map[string]string{"APP_ENV": "local"}))
	listing := local.Command("list").AssertSuccessful()
	for _, name := range []string{"verify:doctor", "verify:up", "verify:login", "verify:oauth", "verify:wait", "verify:visit", "verify:inspect", "verify:mail", "verify:foreign", "verify:publication", "verify:browser", "verify:down", "verify:stale", "verify:status"} {
		listing.AssertOutputContains(name)
	}

	tests.New(t).Command("list").AssertSuccessful().AssertOutputMissing("verify:")
	tests.New(t).CommandArgs([]string{"verify:status"}).AssertExitCode(2)
}

func TestVerifyLeversRejectBadArgumentsBeforeTouchingAnything(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"APP_ENV": "local"}))

	client.CommandArgs([]string{"verify:up", "Bad_Slug"}).AssertExitCode(1).AssertErrorOutputContains("must be lowercase letters, digits and dashes")
	client.CommandArgs([]string{"verify:login", "../demo"}).AssertExitCode(1).AssertErrorOutputContains("must be lowercase letters, digits and dashes")
	client.CommandArgs([]string{"verify:publication", "../demo"}).AssertExitCode(1).AssertErrorOutputContains("must be lowercase letters, digits and dashes")
	client.CommandArgs([]string{"verify:up"}).AssertExitCode(2)
	client.CommandArgs([]string{"verify:visit", "demo", "GET"}).AssertExitCode(2)
	client.CommandArgs([]string{"verify:visit", "demo", "GET", "login"}).AssertExitCode(1).AssertErrorOutputContains("path must start with /")
	client.CommandArgs([]string{"verify:visit", "demo", "FETCH", "/"}).AssertExitCode(1).AssertErrorOutputContains("method")
	client.CommandArgs([]string{"verify:inspect", "demo", "--out", "../escape"}).AssertExitCode(1).AssertErrorOutputContains("--out")
	client.CommandArgs([]string{"verify:up", "demo", "--fetch-minutes", "5"}).AssertExitCode(2)
}

func TestInspectSnapshotsTheRunDatabase(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)

	title := "Example News"
	user := client.Create(factories.User, func(u *models.User) { u.DID = "did:plc:inspectreaderexample" })
	feed := client.Create(factories.Feed, func(f *models.Feed) { f.FeedURL = "https://news.example.com/feed.xml" })
	client.Create(factories.Subscription.For(&user, "user").For(&feed, "feed"), func(s *models.Subscription) {
		s.Rkey, s.Title, s.IsPrimary = "3subexample", &title, true
	})
	client.Create(factories.Save.For(&user, "user"), func(s *models.Save) {
		s.Rkey, s.ItemURL = "3saveexample", "https://news.example.com/posts/1"
	})
	client.Create(factories.NewsletterAddress, func(a *models.NewsletterAddress) {
		a.UserID, a.LocalPart = user.ID, "exampleletters"
		a.CreatedAt, a.UpdatedAt = now, now
	})
	other := client.Create(factories.User, func(u *models.User) { u.DID = "did:plc:inspectotherexample" })
	client.Create(factories.NewsletterAddress, func(a *models.NewsletterAddress) {
		a.UserID, a.LocalPart = other.ID, "otherletters"
		a.CreatedAt, a.UpdatedAt = now, now
	})
	client.Create(factories.NewsletterSource, func(s *models.NewsletterSource) {
		s.ID, s.UserID, s.SourceKey, s.IdentityKind, s.Title = "01JEXAMPLESOURCE000000000A", user.ID, "manual:example", models.NewsletterIdentityManual, "Example Letters"
		s.CreatedAt, s.UpdatedAt = now, now
	})
	issue := "Example Issue"
	client.Create(factories.NewsletterMessage, func(m *models.NewsletterMessage) {
		m.ID, m.UserID, m.SourceID, m.Slug, m.DedupeKey = "01JEXAMPLEMESSAGE00000000A", user.ID, "01JEXAMPLESOURCE000000000A", "example-issue", "example"
		m.Title, m.ReceivedAt, m.HasBlockedRemoteImages = &issue, now, true
		m.CreatedAt, m.UpdatedAt = now, now
	})
	trigger := "login"
	client.Create(factories.SyncRun, func(r *models.SyncRun) {
		r.ID, r.UserID, r.Trigger, r.Status, r.StartedAt = "01JEXAMPLERUN0000000000000", &user.ID, &trigger, models.SyncRunDone, now
		r.CreatedAt, r.UpdatedAt = now, now
	})

	snapshot, err := commands.SnapshotRun(ctx)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"counts":               `{"failed_jobs":0,"feed_entries":0,"feeds":1,"jobs":0,"newsletter_addresses":2,"newsletter_messages":1,"newsletter_receipts":0,"newsletter_saves":0,"newsletter_sources":1,"oauth_sessions":0,"saves":1,"subscriptions":1,"sync_runs":1,"users":2}`,
		"subscriptions":        `[{"did":"did:plc:inspectreaderexample","feed_url":"https://news.example.com/feed.xml","is_primary":true,"kind":"rss","rkey":"3subexample","title":"Example News"}]`,
		"saves":                `[{"did":"did:plc:inspectreaderexample","feed_url":null,"item_url":"https://news.example.com/posts/1","rkey":"3saveexample"}]`,
		"newsletter_addresses": `[{"did":"did:plc:inspectreaderexample","local_part":"exampleletters"},{"did":"did:plc:inspectotherexample","local_part":"otherletters"}]`,
		"newsletter_sources":   `[{"deleted":false,"did":"did:plc:inspectreaderexample","id":"01JEXAMPLESOURCE000000000A","is_primary":false,"status":"active","title":"Example Letters"}]`,
		"newsletter_receipts":  `[]`,
		"newsletter_messages":  `[{"did":"did:plc:inspectreaderexample","entry_slug":"example-issue","has_blocked_remote_images":true,"id":"01JEXAMPLEMESSAGE00000000A","remote_images_allowed":false,"source_id":"01JEXAMPLESOURCE000000000A","title":"Example Issue"}]`,
		"sync_runs":            `[{"did":"did:plc:inspectreaderexample","feed_url":null,"id":"01JEXAMPLERUN0000000000000","kind":"sync_user","status":"done","trigger":"login"}]`,
	}
	for key, value := range want {
		if encoded, _ := json.Marshal(got[key]); string(encoded) != value {
			t.Errorf("%s = %s\nwant %s", key, encoded, value)
		}
	}
}
