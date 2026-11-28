package newsletter

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"morgenblau/internal/database/db"
)

func TestAddressIsExplicitlyCreatedStableAndOwnerScoped(t *testing.T) {
	service, _, _ := newTestService(t)
	ctx := context.Background()

	if _, err := service.Address(ctx, "did:plc:alice"); err != ErrNotFound {
		t.Fatalf("Address before creation error = %v, want ErrNotFound", err)
	}

	first, err := service.CreateAddress(ctx, "did:plc:alice")
	if err != nil {
		t.Fatal(err)
	}
	again, err := service.Address(ctx, "did:plc:alice")
	if err != nil {
		t.Fatal(err)
	}
	other, err := service.CreateAddress(ctx, "did:plc:bob")
	if err != nil {
		t.Fatal(err)
	}
	if first != again {
		t.Fatalf("address changed: %q then %q", first, again)
	}
	if first == other || !strings.HasSuffix(first, "@news.example") {
		t.Fatalf("addresses = %q, %q", first, other)
	}
}

func TestCreateAddressConcurrentCallsReturnOneStableAddress(t *testing.T) {
	service, _, _ := newTestService(t)
	const callers = 16
	start := make(chan struct{})
	results := make(chan string, callers)
	errs := make(chan error, callers)
	var ready sync.WaitGroup
	ready.Add(callers)
	var done sync.WaitGroup
	for range callers {
		done.Add(1)
		go func() {
			defer done.Done()
			ready.Done()
			<-start
			address, err := service.CreateAddress(context.Background(), "did:plc:alice")
			if err != nil {
				errs <- err
				return
			}
			results <- address
		}()
	}
	ready.Wait()
	close(start)
	done.Wait()
	close(results)
	close(errs)

	for err := range errs {
		t.Fatalf("concurrent CreateAddress error = %v", err)
	}
	var first string
	for address := range results {
		if first == "" {
			first = address
		} else if address != first {
			t.Fatalf("concurrent addresses differ: %q and %q", first, address)
		}
	}
	if first == "" {
		t.Fatal("no address returned")
	}
}

func TestSaveMessageReturnsNotFoundWhenStopWinsAfterReadBeforeWrite(t *testing.T) {
	service, _, writer := newTestService(t)
	sourceID := seedSource(t, writer, "did:plc:alice", "source-a", SourceActive)
	messageID := seedMessage(t, writer, "did:plc:alice", sourceID, "race", "dedupe-race")

	stop, err := writer.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := stop.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			t.Error(err)
		}
	}()
	waitsBefore := writer.Stats().WaitCount
	saveResult := make(chan error, 1)
	go func() {
		_, err := service.SaveMessage(context.Background(), "did:plc:alice", messageID)
		saveResult <- err
	}()

	deadline := time.Now().Add(5 * time.Second)
	for writer.Stats().WaitCount == waitsBefore && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if writer.Stats().WaitCount == waitsBefore {
		t.Fatal("SaveMessage did not reach its write transaction")
	}
	if _, err := stop.Exec(`UPDATE newsletter_sources SET status = 'stopped' WHERE did = ? AND id = ?`, "did:plc:alice", sourceID); err != nil {
		t.Fatal(err)
	}
	if _, err := stop.Exec(`DELETE FROM newsletter_messages WHERE did = ? AND source_id = ? AND NOT EXISTS (
		SELECT 1 FROM newsletter_saves WHERE did = newsletter_messages.did AND message_id = newsletter_messages.id
	)`, "did:plc:alice", sourceID); err != nil {
		t.Fatal(err)
	}
	if err := stop.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-saveResult; !errors.Is(err, ErrNotFound) {
		t.Fatalf("SaveMessage error = %v, want ErrNotFound after stop committed", err)
	}
}

func TestGetSourceReadsOnlyRequestedSourceAndIncludesItsStats(t *testing.T) {
	service, reader, writer := newTestService(t)
	ctx := context.Background()
	targetID := seedSource(t, writer, "did:plc:alice", "target", SourceActive)
	otherID := seedSource(t, writer, "did:plc:alice", "other", SourceActive)
	seedMessageAt(t, writer, "did:plc:alice", targetID, "recent", "dedupe-recent", testNow.Add(-time.Hour))
	seedMessageAt(t, writer, "did:plc:alice", targetID, "older", "dedupe-older", testNow.AddDate(0, 0, -35))
	seedMessage(t, writer, "did:plc:alice", otherID, "unrelated", "dedupe-unrelated")
	if _, err := service.SaveMessage(ctx, "did:plc:alice", "recent"); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Exec(`UPDATE newsletter_sources SET tags = 'not-json' WHERE did = ? AND id = ?`, "did:plc:alice", otherID); err != nil {
		t.Fatal(err)
	}
	source, err := service.GetSource(ctx, "did:plc:alice", targetID)
	if err != nil {
		t.Fatalf("GetSource error = %v", err)
	}
	if source.ID != targetID || source.IssueCount != 2 || source.SavedCount != 1 || source.Count7d != 1 || source.Count28d != 1 || source.Count56d != 2 || source.Count84d != 2 {
		t.Fatalf("GetSource details = %+v", source)
	}
	if source.LatestEntrySlug != "recent" {
		t.Fatalf("GetSource LatestEntrySlug = %q, want the most recently received issue", source.LatestEntrySlug)
	}
	if got := countRows(t, reader, "newsletter_sources"); got != 2 {
		t.Fatalf("source count = %d, want 2", got)
	}
	empty := seedSource(t, writer, "did:plc:alice", "empty", SourceActive)
	if source, err := service.GetSource(ctx, "did:plc:alice", empty); err != nil || source.LatestEntrySlug != "" {
		t.Fatalf("empty source LatestEntrySlug = %q, %v; want none", source.LatestEntrySlug, err)
	}
}

func TestStopRetainsSavedIssueAndUnsaveDeletesIt(t *testing.T) {
	service, reader, writer := newTestService(t)
	ctx := context.Background()
	sourceID := seedSource(t, writer, "did:plc:alice", "source-a", SourceActive)
	savedMessageID := seedMessage(t, writer, "did:plc:alice", sourceID, "saved", "dedupe-saved")
	seedMessage(t, writer, "did:plc:alice", sourceID, "unsaved", "dedupe-unsaved")
	save, err := service.SaveMessage(ctx, "did:plc:alice", savedMessageID)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"saved", "unsaved"} {
		if err := service.MarkOpened(ctx, "did:plc:alice", id); err != nil {
			t.Fatal(err)
		}
	}

	stopped, err := service.StopSource(ctx, "did:plc:alice", sourceID)
	if err != nil {
		t.Fatal(err)
	}
	if stopped.Status != SourceStopped {
		t.Fatalf("status = %q", stopped.Status)
	}
	if stopped.IssueCount != 1 || stopped.SavedCount != 1 {
		t.Fatalf("stopped source counts = %d issues, %d saves", stopped.IssueCount, stopped.SavedCount)
	}
	if got := countRows(t, reader, "newsletter_messages"); got != 1 {
		t.Fatalf("message count after stop = %d, want 1", got)
	}
	if got := countRows(t, reader, "entry_opens"); got != 1 {
		t.Fatalf("open count after stop = %d, want only the saved issue's", got)
	}
	if err := service.DeleteSave(ctx, "did:plc:alice", save.ID); err != nil {
		t.Fatal(err)
	}
	if got := countRows(t, reader, "newsletter_messages"); got != 0 {
		t.Fatalf("message count after unsave = %d, want 0", got)
	}
	if got := countRows(t, reader, "entry_opens"); got != 0 {
		t.Fatalf("open count after unsave = %d, want 0", got)
	}
}

func TestPatchSourceChangesOnlyTheFieldsItNames(t *testing.T) {
	service, _, writer := newTestService(t)
	ctx := context.Background()
	sourceID := seedSource(t, writer, "did:plc:alice", "source-a", SourceActive)
	if _, err := writer.Exec(`UPDATE newsletter_sources SET is_primary = 1, tags = '["weekly"]' WHERE id = ?`, sourceID); err != nil {
		t.Fatal(err)
	}
	title := "  Example Letter  "
	renamed, err := service.PatchSource(ctx, "did:plc:alice", sourceID, SourcePatch{Title: &title})
	if err != nil {
		t.Fatal(err)
	}
	if renamed.Title != "Example Letter" || !renamed.Primary || strings.Join(renamed.Tags, ",") != "weekly" {
		t.Fatalf("after rename = title %q, primary %v, tags %v", renamed.Title, renamed.Primary, renamed.Tags)
	}
	accented := strings.Repeat("é", 64)
	tags := []string{"design", accented}
	retagged, err := service.PatchSource(ctx, "did:plc:alice", sourceID, SourcePatch{Tags: &tags})
	if err != nil {
		t.Fatal(err)
	}
	if retagged.Title != "Example Letter" || !retagged.Primary || strings.Join(retagged.Tags, ",") != "design,"+accented {
		t.Fatalf("after retag = title %q, primary %v, tags %v", retagged.Title, retagged.Primary, retagged.Tags)
	}
	notPrimary := false
	unmarked, err := service.PatchSource(ctx, "did:plc:alice", sourceID, SourcePatch{Primary: &notPrimary})
	if err != nil {
		t.Fatal(err)
	}
	if unmarked.Title != "Example Letter" || unmarked.Primary || len(unmarked.Tags) != 2 {
		t.Fatalf("after unmark = title %q, primary %v, tags %v", unmarked.Title, unmarked.Primary, unmarked.Tags)
	}
}

func TestPatchSourceRejectsInvalidFieldsWithoutChangingAnything(t *testing.T) {
	service, _, writer := newTestService(t)
	ctx := context.Background()
	sourceID := seedSource(t, writer, "did:plc:alice", "source-a", SourceActive)
	blank := "   "
	tooLong := []string{strings.Repeat("a", 65)}
	empty := []string{" "}
	for name, patch := range map[string]SourcePatch{
		"blank title": {Title: &blank},
		"long tag":    {Tags: &tooLong},
		"empty tag":   {Tags: &empty},
	} {
		if _, err := service.PatchSource(ctx, "did:plc:alice", sourceID, patch); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: error = %v, want ErrInvalid", name, err)
		}
	}
	title := "Example Letter"
	if _, err := service.PatchSource(ctx, "did:plc:bob", sourceID, SourcePatch{Title: &title}); !errors.Is(err, ErrNotFound) {
		t.Errorf("other owner: error = %v, want ErrNotFound", err)
	}
	source, err := service.GetSource(ctx, "did:plc:alice", sourceID)
	if err != nil {
		t.Fatal(err)
	}
	if source.Title != "source-a" || len(source.Tags) != 0 {
		t.Fatalf("source changed = title %q, tags %v", source.Title, source.Tags)
	}
}

func TestOwnerCannotReadOrMutateAnotherOwnersNewsletter(t *testing.T) {
	service, _, writer := newTestService(t)
	ctx := context.Background()
	sourceID := seedSource(t, writer, "did:plc:alice", "source-a", SourceActive)
	messageID := seedMessage(t, writer, "did:plc:alice", sourceID, "private", "dedupe-private")

	if _, err := service.GetSource(ctx, "did:plc:bob", sourceID); err != ErrNotFound {
		t.Fatalf("GetSource error = %v", err)
	}
	if _, err := service.AllowRemoteImages(ctx, "did:plc:bob", messageID); err != ErrNotFound {
		t.Fatalf("AllowRemoteImages error = %v", err)
	}
	if _, err := service.SaveMessage(ctx, "did:plc:bob", messageID); err != ErrNotFound {
		t.Fatalf("SaveMessage error = %v", err)
	}
}

func TestNewsletterRowsRequireMatchingOwnerRelationships(t *testing.T) {
	service, _, writer := newTestService(t)
	ctx := context.Background()
	if _, err := service.CreateAddress(ctx, "did:plc:alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.CreateAddress(ctx, "did:plc:bob"); err != nil {
		t.Fatal(err)
	}
	bobAddress, err := service.Address(ctx, "did:plc:bob")
	if err != nil {
		t.Fatal(err)
	}
	sourceID := seedSource(t, writer, "did:plc:alice", "source-a", SourceActive)
	messageID := seedMessage(t, writer, "did:plc:alice", sourceID, "message-a", "dedupe-a")
	now := testNow.Format(time.RFC3339Nano)

	_, err = writer.Exec(`INSERT INTO newsletter_sources
		(id, did, source_key, identity_kind, title, sender_address, created_at, updated_at)
		VALUES ('source-unowned', 'did:plc:carol', 'source-unowned', 'manual', 'Unowned', '', ?, ?)`, now, now)
	if err == nil {
		t.Fatal("source insert succeeded without an owner address")
	}

	_, err = writer.Exec(`INSERT INTO newsletter_messages
		(id, did, source_id, entry_slug, dedupe_key, sender_address, received_at, created_at, updated_at)
		VALUES ('message-cross-owner', 'did:plc:bob', ?, 'message-cross-owner', 'cross-owner', '', ?, ?, ?)`, sourceID, now, now, now)
	if err == nil {
		t.Fatal("message insert succeeded with another owner's source")
	}

	_, err = writer.Exec(`INSERT INTO newsletter_saves (id, did, message_id, created_at)
		VALUES ('save-cross-owner', 'did:plc:bob', ?, ?)`, messageID, now)
	if err == nil {
		t.Fatal("save insert succeeded for another owner's message")
	}

	_, err = writer.Exec(`INSERT INTO newsletter_receipts
		(id, did, envelope_from, recipient, recipient_local_part, received_at, raw_mime, reserved_bytes, created_at)
		VALUES ('receipt-cross-owner', 'did:plc:alice', '', ?, ?, ?, X'01', 1, ?)`, bobAddress, strings.Split(bobAddress, "@")[0], now, now)
	if err == nil {
		t.Fatal("receipt insert succeeded for another owner's inbound address")
	}
}

func TestMoveMessageToNewSourceDoesNotChangeDeliveryDedupe(t *testing.T) {
	service, reader, writer := newTestService(t)
	ctx := context.Background()
	sourceID := seedSource(t, writer, "did:plc:alice", "source-a", SourceActive)
	messageID := seedMessage(t, writer, "did:plc:alice", sourceID, "move", "delivery-key")

	destination, err := service.MoveMessage(ctx, "did:plc:alice", messageID, MoveTarget{NewSourceTitle: "Filed manually"})
	if err != nil {
		t.Fatal(err)
	}
	if destination.ID == sourceID || destination.Title != "Filed manually" {
		t.Fatalf("destination = %+v", destination)
	}
	_, err = db.New(writer).CreateNewsletterMessage(ctx, db.CreateNewsletterMessageParams{
		ID: "retry", Did: "did:plc:alice", SourceID: sourceID, EntrySlug: "retry", DedupeKey: "delivery-key",
		SenderAddress: "sender@example.com", ReceivedAt: testNow.Format(time.RFC3339Nano), CreatedAt: testNow.Format(time.RFC3339Nano),
	})
	if err != sql.ErrNoRows {
		t.Fatalf("retry insert error = %v, want sql.ErrNoRows", err)
	}
	if got := countRows(t, reader, "newsletter_messages"); got != 1 {
		t.Fatalf("message count = %d, want 1", got)
	}
}

func TestDigestBoundsIncludeFractionalMidnightAndExcludeNextDay(t *testing.T) {
	service, _, writer := newTestService(t)
	ctx := context.Background()
	sourceID := seedSource(t, writer, "did:plc:alice", "source-a", SourceActive)
	start := time.Date(2026, 9, 20, 0, 0, 0, 0, time.UTC)
	seedMessageAt(t, writer, "did:plc:alice", sourceID, "midnight", "digest-midnight", start)
	seedMessageAt(t, writer, "did:plc:alice", sourceID, "fraction", "digest-fraction", start.Add(500*time.Millisecond))
	seedMessageAt(t, writer, "did:plc:alice", sourceID, "next", "digest-next", start.Add(24*time.Hour))

	items, err := service.ListDigestMessages(ctx, "did:plc:alice", start, start.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].ID != "fraction" || items[1].ID != "midnight" {
		t.Fatalf("digest items = %+v", items)
	}
}

func TestListDigestMessagesRequiresDateBounds(t *testing.T) {
	service, _, _ := newTestService(t)
	if _, err := service.ListDigestMessages(context.Background(), "did:plc:alice", time.Time{}, time.Time{}); err != ErrInvalid {
		t.Fatalf("ListDigestMessages without bounds error = %v, want ErrInvalid", err)
	}
}

func TestCatchupMessagesCarryTheirSourcesRhythmAndTheOwnersOpens(t *testing.T) {
	service, _, writer := newTestService(t)
	ctx := context.Background()
	start := testNow.Add(-7 * 24 * time.Hour)
	sourceID := seedSource(t, writer, "did:plc:alice", "source-a", SourceActive)
	seedMessageAt(t, writer, "did:plc:alice", sourceID, "old", "catchup-old", testNow.Add(-40*24*time.Hour))
	seedMessageAt(t, writer, "did:plc:alice", sourceID, "recent", "catchup-recent", testNow.Add(-2*24*time.Hour))
	seedMessageAt(t, writer, "did:plc:alice", sourceID, "latest", "catchup-latest", testNow.Add(-time.Hour))
	bobSource := seedSource(t, writer, "did:plc:bob", "source-b", SourceActive)
	seedMessageAt(t, writer, "did:plc:bob", bobSource, "bob", "catchup-bob", testNow.Add(-time.Hour))

	if err := service.MarkOpened(ctx, "did:plc:alice", "recent"); err != nil {
		t.Fatal(err)
	}
	if err := service.MarkOpened(ctx, "did:plc:alice", "bob"); err != ErrNotFound {
		t.Fatalf("opening another owner's message error = %v, want ErrNotFound", err)
	}

	sameDay, err := service.ListCatchupMessages(ctx, "did:plc:alice", start, testNow, testNow.Add(-30*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(sameDay) != 2 || sameDay[1].Opened {
		t.Fatalf("catchup ending at the open = %+v, want the open not to count yet", sameDay)
	}
	items, err := service.ListCatchupMessages(ctx, "did:plc:alice", start, testNow.Add(time.Second), testNow.Add(-30*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].ID != "latest" || items[1].ID != "recent" {
		t.Fatalf("catchup items = %+v", items)
	}
	latest, recent := items[0], items[1]
	if latest.Opened || !recent.Opened {
		t.Errorf("opened = latest %v, recent %v; want only recent", latest.Opened, recent.Opened)
	}
	if latest.PreviousReceivedAt == nil || !latest.PreviousReceivedAt.Equal(recent.ReceivedAt) {
		t.Errorf("latest previous = %v, want the recent issue", latest.PreviousReceivedAt)
	}
	if recent.PreviousReceivedAt == nil || !recent.PreviousReceivedAt.Equal(testNow.Add(-40*24*time.Hour)) {
		t.Errorf("recent previous = %v, want the old issue outside the window", recent.PreviousReceivedAt)
	}
	if latest.RecentCount != 2 {
		t.Errorf("recent count = %d, want the 2 issues since the frequency bound", latest.RecentCount)
	}
}

func TestRemoteImagePermissionIsRememberedPerMessage(t *testing.T) {
	service, _, writer := newTestService(t)
	ctx := context.Background()
	sourceID := seedSource(t, writer, "did:plc:alice", "source-a", SourceActive)
	messageID := seedMessage(t, writer, "did:plc:alice", sourceID, "images", "dedupe-images")
	seedMessage(t, writer, "did:plc:alice", sourceID, "other", "dedupe-other")

	message, err := service.AllowRemoteImages(ctx, "did:plc:alice", messageID)
	if err != nil {
		t.Fatal(err)
	}
	if !message.RemoteImagesAllowed || message.HasBlockedRemoteImages || message.BodyHTML != "<p>remote</p>" {
		t.Fatalf("message after consent = %+v", message)
	}
	again, err := service.GetMessageBySlug(ctx, "did:plc:alice", "images")
	if err != nil || !again.RemoteImagesAllowed || again.BodyHTML != "<p>remote</p>" {
		t.Fatalf("remembered message = %+v, %v", again, err)
	}
	other, err := service.GetMessageBySlug(ctx, "did:plc:alice", "other")
	if err != nil || other.RemoteImagesAllowed || !other.HasBlockedRemoteImages || other.BodyHTML != "<p>blocked</p>" {
		t.Fatalf("other message after consent elsewhere = %+v, %v", other, err)
	}
}

var testNow = time.Date(2026, 9, 20, 10, 0, 0, 0, time.UTC)

func newTestService(t *testing.T) (*Service, *sql.DB, *sql.DB) {
	return newTestServiceWithConfig(t, Config{Domain: "news.example"})
}

func newTestServiceWithConfig(t *testing.T, cfg Config) (*Service, *sql.DB, *sql.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "newsletter.db")
	applyNewsletterTestMigrations(t, path)
	dsn := "file:" + path + "?_pragma=foreign_keys(on)&_pragma=busy_timeout(5000)"
	writer, err := sql.Open("sqlite", dsn+"&_txlock=immediate")
	if err != nil {
		t.Fatal(err)
	}
	writer.SetMaxOpenConns(1)
	reader, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reader.Close(); writer.Close() })
	service := NewService(reader, writer, cfg)
	service.now = func() time.Time { return testNow }
	return service, reader, writer
}

func applyNewsletterTestMigrations(t *testing.T, databasePath string) {
	t.Helper()
	goosePath, err := exec.LookPath("goose")
	if err != nil {
		t.Fatal("goose CLI is required for newsletter storage tests; install github.com/pressly/goose/v3/cmd/goose at the GOOSE_VERSION .github/workflows/ci.yml pins")
	}
	migrationDir, err := filepath.Abs(filepath.Join("..", "database", "migrations"))
	if err != nil {
		t.Fatal(err)
	}
	output, err := exec.Command(goosePath, "-dir", migrationDir, "sqlite3", databasePath, "up").CombinedOutput()
	if err != nil {
		t.Fatalf("goose migration: %v\n%s", err, output)
	}
}

func seedSource(t *testing.T, writer *sql.DB, did, id string, status SourceStatus) string {
	t.Helper()
	now := testNow.Format(time.RFC3339Nano)
	localPart := "seed-" + strings.NewReplacer(":", "-").Replace(did)
	if _, err := writer.Exec(`INSERT INTO newsletter_addresses (did, local_part, created_at)
		VALUES (?, ?, ?) ON CONFLICT (did) DO NOTHING`, did, localPart, now); err != nil {
		t.Fatal(err)
	}
	_, err := writer.Exec(`INSERT INTO newsletter_sources
		(id, did, source_key, identity_kind, identity_value, title, sender_address, status, created_at, updated_at)
		VALUES (?, ?, ?, 'from', ?, ?, 'sender@example.com', ?, ?, ?)`, id, did, "from:"+id, id+"@example.com", id, status, now, now)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func seedMessage(t *testing.T, writer *sql.DB, did, sourceID, id, dedupe string) string {
	return seedMessageAt(t, writer, did, sourceID, id, dedupe, testNow)
}

func seedMessageAt(t *testing.T, writer *sql.DB, did, sourceID, id, dedupe string, receivedAt time.Time) string {
	t.Helper()
	now := formatTime(receivedAt)
	_, err := writer.Exec(`INSERT INTO newsletter_messages
		(id, did, source_id, entry_slug, dedupe_key, title, sender_address, received_at,
		 body_html_blocked, body_html_remote, body_text, has_blocked_remote_images, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, 'sender@example.com', ?, '<p>blocked</p>', '<p>remote</p>', 'body', 1, ?, ?)`, id, did, sourceID, id, dedupe, id, now, now, now)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func countRows(t *testing.T, reader *sql.DB, table string) int {
	t.Helper()
	var count int
	if err := reader.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestSaveTagsStayWithTheOwnersSaveAndReachTheReader(t *testing.T) {
	service, _, writer := newTestService(t)
	ctx := context.Background()
	sourceID := seedSource(t, writer, "did:plc:alice", "source-a", SourceActive)
	messageID := seedMessage(t, writer, "did:plc:alice", sourceID, "saved", "dedupe-saved")
	save, err := service.SaveMessage(ctx, "did:plc:alice", messageID)
	if err != nil {
		t.Fatal(err)
	}

	got, err := service.SetSaveTags(ctx, "did:plc:alice", save.ID, []string{" read-later ", "Read-Later", "design"})
	if err != nil {
		t.Fatalf("SetSaveTags error = %v", err)
	}
	if strings.Join(got, ",") != "read-later,design" {
		t.Fatalf("tags = %v", got)
	}
	message, err := service.getMessage(ctx, "did:plc:alice", messageID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(message.SaveTags, ",") != "read-later,design" {
		t.Errorf("message save tags = %v", message.SaveTags)
	}
	items, err := service.ListSaves(ctx, "did:plc:alice")
	if err != nil || len(items) != 1 || strings.Join(items[0].Tags, ",") != "read-later,design" {
		t.Errorf("ListSaves = %+v (%v)", items, err)
	}
	if len(items) == 1 && (items[0].SourceID != sourceID || items[0].Text != "body") {
		t.Errorf("ListSaves source = %q, text = %q; the Library shows the source and measures the text for its reading time", items[0].SourceID, items[0].Text)
	}
	if all, err := service.ListSaveTags(ctx, "did:plc:alice"); err != nil || strings.Join(all, ",") != "read-later,design" {
		t.Errorf("ListSaveTags = %v (%v)", all, err)
	}

	if _, err := service.SetSaveTags(ctx, "did:plc:bob", save.ID, []string{"x"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("another reader's save: err = %v, want ErrNotFound", err)
	}
	if _, err := service.SetSaveTags(ctx, "did:plc:alice", save.ID, []string{strings.Repeat("x", 65)}); !errors.Is(err, ErrInvalid) {
		t.Errorf("overlong tag: err = %v, want ErrInvalid", err)
	}
	if got, err := service.SetSaveTags(ctx, "did:plc:alice", save.ID, nil); err != nil || len(got) != 0 {
		t.Errorf("clearing tags = %v (%v)", got, err)
	}
}

func TestTagLimitsMatchTheSubscriptionAndSaveLexicons(t *testing.T) {
	for _, record := range []string{"subscription", "save"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "lexicons", "blue", "morgen", "feed", record+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var lexicon struct {
			Defs struct {
				Main struct {
					Record struct {
						Properties struct {
							Tags struct {
								MaxLength int `json:"maxLength"`
								Items     struct {
									MaxGraphemes int `json:"maxGraphemes"`
								} `json:"items"`
							} `json:"tags"`
						} `json:"properties"`
					} `json:"record"`
				} `json:"main"`
			} `json:"defs"`
		}
		if err := json.Unmarshal(raw, &lexicon); err != nil {
			t.Fatal(err)
		}
		tags := lexicon.Defs.Main.Record.Properties.Tags
		if tags.MaxLength != maxSaveTags || tags.Items.MaxGraphemes != maxTagLength {
			t.Errorf("%s tags allow %d tags of %d graphemes, newsletters allow %d of %d: newsletter sources and saves must take the same tags as feed subscriptions and URL saves", record, tags.MaxLength, tags.Items.MaxGraphemes, maxSaveTags, maxTagLength)
		}
	}
}
