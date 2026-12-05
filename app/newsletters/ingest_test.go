package newsletters_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/queuetest"

	"app/models"
	"app/newsletters"
	"app/services"
)

func TestProcessReceiptCreatesPrivateSourceAndMessageThenDeletesRaw(t *testing.T) {
	client, ctx := newClient(t)
	reader, address := newReader(t, client)

	deliver(t, ctx, issue("Example Weekly <hello@example.com>", "Issue 1", "Hello reader.", "List-ID: Example Weekly <weekly.example.com>"), address)

	source := onlySource(t, ctx, reader.ID)
	if source.Title != "Example Weekly" || source.SenderAddress != "hello@example.com" || source.Status != newsletters.SourceActive || source.IssueCount != 1 {
		t.Fatalf("source = %+v", source)
	}
	entries := sourceEntries(t, ctx, reader.ID, source.ID)
	if len(entries) != 1 || *entries[0].Title != "Issue 1" || !strings.Contains(*entries[0].Body, "Hello reader.") || source.LatestEntrySlug != entries[0].EntrySlug {
		t.Fatalf("entries = %+v", entries)
	}
	if got := count(t, ctx, "newsletter_receipts"); got != 0 {
		t.Fatalf("receipts = %d, want the raw message deleted once processed", got)
	}
}

func TestStoppedSourceDiscardsFutureDeliveryWithoutRetainingRaw(t *testing.T) {
	client, ctx := newClient(t)
	reader, address := newReader(t, client)
	deliver(t, ctx, issue("hello@example.com", "Issue 1", "First."), address)
	source := onlySource(t, ctx, reader.ID)
	if _, err := newsletters.StopSource(ctx, reader.ID, source.ID); err != nil {
		t.Fatal(err)
	}

	deliver(t, ctx, issue("hello@example.com", "Issue 2", "Second."), address)

	if got := count(t, ctx, "newsletter_messages"); got != 0 {
		t.Fatalf("messages = %d, want the stopped source's mail discarded", got)
	}
	if got := count(t, ctx, "newsletter_receipts"); got != 0 {
		t.Fatalf("receipts = %d, want none retained", got)
	}
}

func TestEnableDiscardsBacklogAcceptedWhileSourceWasStopped(t *testing.T) {
	client, ctx := newClient(t)
	reader, address := newReader(t, client)
	deliver(t, ctx, issue("hello@example.com", "Issue 1", "First."), address)
	source := onlySource(t, ctx, reader.ID)
	if _, err := newsletters.StopSource(ctx, reader.ID, source.ID); err != nil {
		t.Fatal(err)
	}
	queued := queuetest.New(client)
	deliver(t, ctx, issue("hello@example.com", "Backlog", "Sent while stopped."), address)
	client.Travel(time.Minute)
	if _, err := newsletters.EnableSource(ctx, reader.ID, source.ID); err != nil {
		t.Fatal(err)
	}
	for _, job := range queued.Pushed[newsletters.ProcessReceipt]() {
		client.Attempt(job.Job).AssertSucceeded()
	}
	client.Travel(time.Minute)
	deliver(t, ctx, issue("hello@example.com", "Issue 3", "After resuming."), address)
	for _, job := range queued.Pushed[newsletters.ProcessReceipt]()[1:] {
		client.Attempt(job.Job).AssertSucceeded()
	}

	entries := sourceEntries(t, ctx, reader.ID, source.ID)
	if len(entries) != 1 || *entries[0].Title != "Issue 3" {
		t.Fatalf("entries = %+v, want only the issue sent after resuming", entries)
	}
}

func TestDeliveryRetryAfterManualMoveDoesNotDuplicateMessage(t *testing.T) {
	client, ctx := newClient(t)
	reader, address := newReader(t, client)
	raw := issue("hello@example.com", "Issue 1", "Body.")
	deliver(t, ctx, raw, address)
	source := onlySource(t, ctx, reader.ID)
	message := sourceEntries(t, ctx, reader.ID, source.ID)[0]
	if _, err := newsletters.MoveMessage(ctx, reader.ID, message.ID, newsletters.MoveTarget{NewSourceTitle: "Example Moved"}); err != nil {
		t.Fatal(err)
	}

	deliver(t, ctx, raw, address)

	if got := count(t, ctx, "newsletter_messages"); got != 1 {
		t.Fatalf("messages = %d, want the redelivery recognised as the moved message", got)
	}
}

func TestReceiptQuotaRejectsAtomicallyAndRecoversAfterCleanup(t *testing.T) {
	client, ctx := newClient(t)
	setConfig(client, newsletters.Config{Domain: "news.example", WebhookSecret: testSecret, OwnerStorageBytes: 100 << 20})
	reader, address := newReader(t, client)
	queued := queuetest.New(client)

	deliver(t, ctx, issue("hello@example.com", "Issue 1", "Body."), address)
	err := newsletters.Deliver(ctx, "bounce@example.com", []byte(issue("hello@example.com", "Issue 2", "Body.")), address)
	if !errors.Is(err, newsletters.ErrStorageQuota) {
		t.Fatalf("second delivery error = %v, want the owner's quota reached", err)
	}
	if got := count(t, ctx, "newsletter_receipts"); got != 1 {
		t.Fatalf("receipts = %d, want only the first reservation", got)
	}
	client.Attempt(queued.Pushed[newsletters.ProcessReceipt]()[0].Job).AssertSucceeded()
	deliver(t, ctx, issue("hello@example.com", "Issue 2", "Body."), address)
	if got := count(t, ctx, "newsletter_receipts"); got != 1 || reader.ID == 0 {
		t.Fatalf("receipts = %d, want the processed reservation freed for the next delivery", got)
	}
}

func TestEveryInlineAssetIsStoredForItsReader(t *testing.T) {
	client, ctx := newClient(t)
	reader, address := newReader(t, client)
	deliver(t, ctx, "From: hello@example.com\r\nSubject: Illustrated\r\nMIME-Version: 1.0\r\n"+
		"Content-Type: multipart/related; boundary=rel\r\n\r\n"+
		"--rel\r\nContent-Type: text/html; charset=utf-8\r\n\r\n"+
		`<img src="cid:cover"><img src="cid:logo">`+"\r\n"+
		"--rel\r\nContent-Type: image/png\r\nContent-ID: <cover>\r\nContent-Transfer-Encoding: base64\r\n\r\niVBORw0KGgo=\r\n"+
		"--rel\r\nContent-Type: image/gif\r\nContent-ID: <logo>\r\nContent-Transfer-Encoding: base64\r\n\r\nR0lGODlh\r\n"+
		"--rel--\r\n", address)

	owners, err := db.Table("newsletter_inline_assets").OrderBy("content_id").Pluck[int64](ctx, "user_id")
	if err != nil {
		t.Fatal(err)
	}
	if len(owners) != 2 || owners[0] != reader.ID || owners[1] != reader.ID {
		t.Fatalf("asset owners = %v, want both inline images stored for reader %d", owners, reader.ID)
	}
}

func TestMalformedAcceptedMIMEBecomesReadableIssue(t *testing.T) {
	client, ctx := newClient(t)
	reader, address := newReader(t, client)
	deliver(t, ctx, "From: broken@example.com\r\nSubject: Broken\r\nContent-Type: multipart/mixed; boundary=never\r\n\r\nunclosed <script>alert(1)</script>", address)

	source := onlySource(t, ctx, reader.ID)
	entries := sourceEntries(t, ctx, reader.ID, source.ID)
	if len(entries) != 1 || strings.Contains(*entries[0].Body, "<script") || !strings.Contains(*entries[0].Body, "unclosed") {
		t.Fatalf("entries = %+v", entries)
	}
}

func TestFailedProcessingKeepsTheReceiptWithAPrivacySafeErrorAndBacksOff(t *testing.T) {
	client, ctx := newClient(t)
	_, address := newReader(t, client)
	queued := queuetest.New(client)
	deliver(t, ctx, issue("hello@example.com", "Issue 1", "Private body."), address)
	refuseMessages(t, client)

	job := queued.Pushed[newsletters.ProcessReceipt]()[0].Job
	if first := client.Attempt(job).AssertFailed(); !first.Retryable {
		t.Fatal("the first failed attempt is not retryable")
	}
	if second := client.Attempt(job, queuetest.Number(2)).AssertFailed(); !second.Retryable {
		t.Fatal("the second failed attempt is not retryable")
	}
	options := job.JobOptions()
	wantBackoff := []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 16 * time.Minute, 32 * time.Minute}
	if options.Tries != 7 || !slices.Equal(options.Backoff, wantBackoff) {
		t.Fatalf("options = %+v, want seven tries backing off %v", options, wantBackoff)
	}

	receipt, err := db.Table("newsletter_receipts").First[models.NewsletterReceipt](ctx)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Attempts != 2 || receipt.LastError == nil || *receipt.LastError != "processing failed" || receipt.NextAttemptAt == nil || !receipt.NextAttemptAt.Equal(testNow.Add(94*time.Minute)) {
		t.Fatalf("receipt = %+v, want two attempts, a generic error and a sweep only after the framework's retries", receipt)
	}
	if got := newsletters.ReceiptBackoff(40); got != 32*time.Minute {
		t.Fatalf("backoff cap = %s, want 32m", got)
	}
}

func TestSweepRedispatchesDueAndStuckReceiptsOnly(t *testing.T) {
	client, ctx := newClient(t)
	_, address := newReader(t, client)
	queued := queuetest.New(client)
	deliver(t, ctx, issue("hello@example.com", "Stuck", "Body."), address)
	client.Travel(5 * time.Minute)
	deliver(t, ctx, issue("hello@example.com", "Fresh", "Body."), address)

	client.Travel(6 * time.Minute)
	dispatched, err := newsletters.SweepReceipts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if dispatched != 1 {
		t.Fatalf("dispatched = %d, want only the receipt older than ten minutes", dispatched)
	}
	queued.AssertPushedTimes[newsletters.ProcessReceipt](3)
	for _, job := range queued.Pushed[newsletters.ProcessReceipt]() {
		client.Attempt(job.Job).AssertSucceeded()
	}
	if got := count(t, ctx, "newsletter_messages"); got != 2 {
		t.Fatalf("messages = %d, want each receipt stored once despite the second dispatch", got)
	}
}

func TestSweepLeavesAFailingReceiptToTheFrameworkRetries(t *testing.T) {
	client, ctx := newClient(t)
	_, address := newReader(t, client)
	queued := queuetest.New(client)
	deliver(t, ctx, issue("hello@example.com", "Issue 1", "Body."), address)
	refuseMessages(t, client)
	client.Attempt(queued.Pushed[newsletters.ProcessReceipt]()[0].Job).AssertFailed()

	client.Travel(94 * time.Minute)
	if dispatched, err := newsletters.SweepReceipts(ctx); err != nil || dispatched != 0 {
		t.Fatalf("dispatched = %d, %v, want none while the framework can still retry", dispatched, err)
	}
	client.Travel(time.Minute)
	if dispatched, err := newsletters.SweepReceipts(ctx); err != nil || dispatched != 1 {
		t.Fatalf("dispatched = %d, %v, want the receipt swept once the framework's retries are spent", dispatched, err)
	}
}

func TestDeleteSourceKeepsSavedIssuesAndLetsTheSenderStartOver(t *testing.T) {
	client, ctx := newClient(t)
	reader, address := newReader(t, client)
	deliver(t, ctx, issue("hello@example.com", "Saved", "Keep me."), address)
	deliver(t, ctx, issue("hello@example.com", "Unsaved", "Drop me."), address)
	source := onlySource(t, ctx, reader.ID)
	entries := sourceEntries(t, ctx, reader.ID, source.ID)
	saveID, err := newsletters.SaveMessage(ctx, reader.ID, entries[1].ID)
	if err != nil {
		t.Fatal(err)
	}

	if err := newsletters.DeleteSource(ctx, reader.ID, source.ID); err != nil {
		t.Fatal(err)
	}
	groups, _ := newsletters.ListSources(ctx, reader.ID)
	if len(groups.Active)+len(groups.Stopped) != 0 {
		t.Fatalf("sources = %+v, want the deleted source hidden", groups)
	}
	saves, _ := newsletters.Saves(ctx, reader.ID)
	if len(saves) != 1 || saves[0].Title != "Saved" {
		t.Fatalf("saves = %+v", saves)
	}

	deliver(t, ctx, issue("hello@example.com", "Again", "New start."), address)
	fresh := onlySource(t, ctx, reader.ID)
	if fresh.ID == source.ID || fresh.IssueCount != 1 {
		t.Fatalf("source = %+v, want a new source for the sender", fresh)
	}

	if err := newsletters.DeleteSave(ctx, reader.ID, saveID); err != nil {
		t.Fatal(err)
	}
	exists, _ := db.Table("newsletter_sources").WhereEq("id", source.ID).Exists(ctx)
	if exists {
		t.Fatal("the deleted source's row outlived its last saved issue")
	}
}

func setConfig(client interface{ Context() context.Context }, cfg newsletters.Config) {
	services.From(client.Context()).Newsletters = cfg
}

func refuseMessages(t *testing.T, client interface{ Context() context.Context }) {
	t.Helper()
	ctx := client.Context()
	for _, statement := range []string{
		`create function refuse_newsletter_message() returns trigger language plpgsql as $$ begin raise exception 'refused'; end $$`,
		`create trigger refuse_newsletter_message before insert on newsletter_messages for each row execute function refuse_newsletter_message()`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
}
