package cutover_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"

	"app/models"
)

func at(t *testing.T, raw string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		t.Fatal(err)
	}
	return parsed.UTC().Truncate(time.Microsecond)
}

func sameTime(t *testing.T, field string, got *time.Time, want string) {
	t.Helper()
	switch {
	case want == "" && got != nil:
		t.Errorf("%s = %v, want NULL", field, *got)
	case want != "" && (got == nil || !got.Equal(at(t, want))):
		t.Errorf("%s = %v, want %s", field, got, at(t, want))
	}
}

func sameJSON(t *testing.T, field string, got any, want string) {
	t.Helper()
	gotJSON, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var g, w any
	if err := json.Unmarshal(gotJSON, &g); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("%s = %s, want %s", field, gotJSON, want)
	}
}

func TestImportCreatesAReaderForEveryDIDTheOldAppKnew(t *testing.T) {
	client := imported(t)

	if n := count(t, client, "users"); n != 3 {
		t.Fatalf("users = %d, want the reader, the neighbour and the reader who only signed in", n)
	}
	r, n, s := reader(t, client, readerDID), reader(t, client, neighbourDID), reader(t, client, signedInDID)
	if !r.PublicFollowing || n.PublicFollowing || s.PublicFollowing {
		t.Errorf("public following = %v %v %v, want only the reader's setting on", r.PublicFollowing, n.PublicFollowing, s.PublicFollowing)
	}
	sameTime(t, "reader created_at", &r.CreatedAt, "2026-10-30T12:00:00Z")
	sameTime(t, "signed-in created_at", &s.CreatedAt, "2026-11-23T11:00:00.25Z")
	if r.Handle != nil {
		t.Errorf("handle = %q, want NULL until the reader signs in", *r.Handle)
	}
}

func TestImportCarriesTheFeedCacheWithItsSlugsAndUndatedEntries(t *testing.T) {
	client := imported(t)

	blog := first[models.Feed](t, client, "feeds", map[string]any{"feed_url": blogFeed})
	if blog.Title == nil || *blog.Title != "Example Blog" || blog.Etag == nil || *blog.Etag != `"v1"` || blog.SiteURL == nil || *blog.SiteURL != "https://blog.example.com/" {
		t.Errorf("blog feed = %+v", blog)
	}
	sameTime(t, "last_fetched_at", blog.LastFetchedAt, "2026-11-20T08:00:00Z")
	sameTime(t, "next_fetch_at", blog.NextFetchAt, "2026-11-20T08:30:00Z")
	sameTime(t, "orphaned_at", blog.OrphanedAt, "")
	generated := first[models.Feed](t, client, "feeds", map[string]any{"feed_url": generatedFeed})
	if generated.ConsecutiveFailures != 2 || generated.LoneFailures != 1 {
		t.Errorf("generated feed failures = %d/%d, want 2/1", generated.ConsecutiveFailures, generated.LoneFailures)
	}

	dated := first[models.FeedEntry](t, client, "feed_entries", map[string]any{"slug": "DatedPost1"})
	if dated.ID != 41 || dated.FeedID != blog.ID || dated.GUID != "https://blog.example.com/posts/dated" || dated.ContentHTML == nil || *dated.ContentHTML != "<p>Dated</p>" || dated.ExtractedBody == nil || dated.ContentType != "blogpost" {
		t.Errorf("dated entry = %+v", dated)
	}
	sameTime(t, "published_at", dated.PublishedAt, "2026-11-19T07:00:00Z")
	sameJSON(t, "metadata", dated.Metadata, `{"author":"Example Author","categories":["essays"]}`)

	undated := first[models.FeedEntry](t, client, "feed_entries", map[string]any{"slug": "UndatedPst"})
	if undated.ID != 42 || undated.FeedID != generated.ID || undated.Metadata != nil {
		t.Errorf("undated entry = %+v", undated)
	}
	sameTime(t, "undated published_at", undated.PublishedAt, "")
	sameTime(t, "undated fetched_at", &undated.FetchedAt, "2026-11-20T08:05:00Z")

	if n := count(t, client, "video_transcripts"); n != 0 {
		t.Errorf("video_transcripts = %d, want the cache dropped", n)
	}
}

func TestImportRestoresTheSubscriptionAndSaveMirrorsWithTheirRkeys(t *testing.T) {
	client := imported(t)
	r, n := reader(t, client, readerDID), reader(t, client, neighbourDID)
	blog := first[models.Feed](t, client, "feeds", map[string]any{"feed_url": blogFeed})

	sub := first[models.Subscription](t, client, "subscriptions", map[string]any{"user_id": r.ID, "rkey": "3blog"})
	if sub.FeedID != blog.ID || sub.AtURI != "at://did:plc:cutoverreader/blue.morgen.feed.subscription/3blog" || !sub.IsPrimary || sub.Title == nil || *sub.Title != "My Blog" || sub.Kind != "rss" {
		t.Errorf("subscription = %+v", sub)
	}
	sameJSON(t, "subscription tags", sub.Tags.V, `["Personal","Reading"]`)
	sameTime(t, "subscription updated_at", &sub.UpdatedAt, "2026-11-03T08:00:00Z")
	untagged := first[models.Subscription](t, client, "subscriptions", map[string]any{"user_id": n.ID, "rkey": "3nbr"})
	sameJSON(t, "untagged subscription tags", untagged.Tags.V, `[]`)
	if total := count(t, client, "subscriptions"); total != 3 {
		t.Errorf("subscriptions = %d, want 3", total)
	}

	save := first[models.Save](t, client, "saves", map[string]any{"user_id": r.ID, "rkey": "3save"})
	if save.ItemURL != "https://blog.example.com/posts/dated" || save.FeedURL == nil || *save.FeedURL != blogFeed {
		t.Errorf("save = %+v", save)
	}
	sameJSON(t, "save tags", save.Tags.V, `["later"]`)
	sameTime(t, "save created_at with an offset", &save.CreatedAt, "2026-11-19T08:30:00Z")
	other := first[models.Save](t, client, "saves", map[string]any{"user_id": n.ID, "rkey": "3nsave"})
	sameTime(t, "save created_at in milliseconds", &other.CreatedAt, "2026-11-19T18:45:12.345Z")
	sameJSON(t, "untagged save tags", other.Tags.V, `[]`)
	if other.FeedURL != nil {
		t.Errorf("save feed_url = %q, want NULL", *other.FeedURL)
	}
}

func TestImportCarriesPrivateNewsletterDataUnderItsOwner(t *testing.T) {
	client := imported(t)
	r, n := reader(t, client, readerDID), reader(t, client, neighbourDID)

	address := first[models.NewsletterAddress](t, client, "newsletter_addresses", map[string]any{"user_id": r.ID})
	if address.LocalPart != readerLocalPart {
		t.Errorf("address = %q, want the local part publishers already send to", address.LocalPart)
	}
	sameTime(t, "address created_at", &address.CreatedAt, "2026-10-30T12:00:00Z")
	first[models.NewsletterAddress](t, client, "newsletter_addresses", map[string]any{"user_id": n.ID, "local_part": neighbourLocalPart})

	weekly := first[models.NewsletterSource](t, client, "newsletter_sources", map[string]any{"id": weeklySource})
	if weekly.UserID != r.ID || weekly.Title != "Example Weekly" || weekly.Status != "active" || !weekly.IsPrimary || weekly.IdentityKind != "list_id" || weekly.UnsubscribeURL == nil || weekly.SourceKey != "list_id:weekly.example.com" {
		t.Errorf("weekly source = %+v", weekly)
	}
	sameJSON(t, "source tags", weekly.Tags.V, `["News"]`)
	sameTime(t, "first_received_at in nanoseconds", weekly.FirstReceivedAt, "2026-11-21T07:30:00.123456Z")
	stopped := first[models.NewsletterSource](t, client, "newsletter_sources", map[string]any{"id": stoppedSource})
	if stopped.Status != "stopped" || stopped.IsPrimary || stopped.SenderName != nil {
		t.Errorf("stopped source = %+v", stopped)
	}
	sameTime(t, "accept_after", stopped.AcceptAfter, "2026-11-25T10:00:00Z")

	message := first[models.NewsletterMessage](t, client, "newsletter_messages", map[string]any{"id": weeklyMessage})
	if message.UserID != r.ID || message.SourceID != weeklySource || message.Slug != "nlWeekly01" || message.BodyHTMLBlocked == nil || !strings.Contains(*message.BodyHTMLBlocked, "/api/newsletter-assets/"+assetToken) || !message.HasBlockedRemoteImages || message.RemoteImagesAllowed || message.StorageBytes != 2048 {
		t.Errorf("message = %+v", message)
	}
	sameJSON(t, "attachment_summary", message.AttachmentSummary, `[{"filename":"report.pdf","mediaType":"application/pdf","size":1234}]`)
	sameTime(t, "received_at", &message.ReceivedAt, "2026-11-21T07:30:00.123456Z")
	sameTime(t, "sent_at", message.SentAt, "2026-11-21T07:00:00Z")
	kept := first[models.NewsletterMessage](t, client, "newsletter_messages", map[string]any{"id": stoppedMessage})
	if kept.SourceID != stoppedSource || !kept.RemoteImagesAllowed || kept.AttachmentSummary != nil || kept.SentAt != nil {
		t.Errorf("saved message of the stopped source = %+v", kept)
	}

	asset := first[models.NewsletterInlineAsset](t, client, "newsletter_inline_assets", map[string]any{"token": assetToken})
	if asset.UserID != r.ID || asset.MessageID != weeklyMessage || asset.MediaType != "image/png" || string(asset.Data) != "\x89PNG\r\n\x1a\n" {
		t.Errorf("inline asset = %+v", asset)
	}

	save := first[models.NewsletterSave](t, client, "newsletter_saves", map[string]any{"id": newsletterSave})
	if save.UserID != r.ID || save.MessageID != stoppedMessage {
		t.Errorf("newsletter save = %+v", save)
	}
	sameJSON(t, "newsletter save tags", save.Tags.V, `["keep"]`)
	if n := count(t, client, "saves"); n != 2 {
		t.Errorf("saves = %d; a newsletter save with a public web URL stays private and never becomes a URL save", n)
	}

	receipt := first[models.NewsletterReceipt](t, client, "newsletter_receipts", map[string]any{"id": pendingReceipt})
	if receipt.UserID != n.ID || receipt.RecipientLocalPart != neighbourLocalPart || string(receipt.RawMIME) != "From: sender@sender.example.com" || receipt.Attempts != 1 || receipt.ReservedBytes != 31 {
		t.Errorf("pending receipt = %+v", receipt)
	}
	sameTime(t, "next_attempt_at", receipt.NextAttemptAt, "2026-12-01T22:05:00Z")
}

func TestImportCarriesOpensOfBothKindsAndSkipsOpensOfGoneEntries(t *testing.T) {
	client := newClient(t)
	client.CommandArgs([]string{"cutover:import", "--from", oldDatabase(t)}).
		AssertSuccessful().
		AssertOutputContains("its entry is gone")
	r := reader(t, client, readerDID)

	opens, err := db.Table("entry_opens").WhereEq("user_id", r.ID).OrderBy("opened_at").Get[models.EntryOpen](client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(opens) != 2 || opens[0].FeedEntryID == nil || *opens[0].FeedEntryID != 41 || opens[1].NewsletterMessageID == nil || *opens[1].NewsletterMessageID != weeklyMessage {
		t.Fatalf("opens = %+v, want the feed open of entry 41 then the newsletter open", opens)
	}
	sameTime(t, "feed opened_at", &opens[0].OpenedAt, "2026-11-20T09:15:00Z")
	if n := count(t, client, "entry_opens"); n != 2 {
		t.Errorf("entry_opens = %d, want the open of a deleted entry skipped", n)
	}
}

func TestImportKeepsGeneratedFeedIDsAndTheirHistory(t *testing.T) {
	client := imported(t)
	r, n := reader(t, client, readerDID), reader(t, client, neighbourDID)

	source := first[models.WebSource](t, client, "web_sources", map[string]any{"id": webSourceID})
	if source.CreatedByUserID != r.ID || source.AnchoredByUserID == nil || *source.AnchoredByUserID != n.ID || source.ListingKey != "news.example.com/writing" || source.SetupSeq != 3 || source.Health != "ok" {
		t.Errorf("web source = %+v", source)
	}
	sameJSON(t, "recipe", source.Recipe.V, `{"version":1,"item":"article h2 a"}`)
	sameJSON(t, "setup_cost", source.SetupCost.V, `{"usd":0.002}`)
	sameTime(t, "offered_at", source.OfferedAt, "")
	sameTime(t, "served_at", source.ServedAt, "2026-11-20T07:00:00Z")
	sameTime(t, "setup_tried_at", &source.SetupTriedAt, "2026-11-02T08:00:00Z")

	undated := first[models.WebSourceItem](t, client, "web_source_items", map[string]any{"web_source_id": webSourceID, "url": "https://news.example.com/posts/undated"})
	if !undated.History || undated.PublishedAt != nil || undated.Position != 1 {
		t.Errorf("undated item = %+v", undated)
	}
	poll := first[models.WebSourcePoll](t, client, "web_source_polls", map[string]any{"id": 7})
	if poll.WebSourceID != webSourceID || poll.ItemCount != 2 || poll.DateFrac != 0.5 || poll.URLTemplate != "/posts/*" {
		t.Errorf("poll = %+v", poll)
	}
	sameJSON(t, "poll titles", poll.Titles.V, `["A dated generated post","An undated generated post"]`)
	repair := first[models.WebSourceRepair](t, client, "web_source_repairs", map[string]any{"id": 3})
	if repair.Cause != "weekly_check" || repair.Outcome != "false_alarm" || !repair.UsedModel || repair.USD != 0.001 {
		t.Errorf("repair = %+v", repair)
	}
	spend := first[models.WebModelSpend](t, client, "web_model_spend", map[string]any{"id": 11})
	if spend.Kind != "setup" || spend.USD != 0.002 {
		t.Errorf("spend = %+v", spend)
	}
	first[models.WebSourceAlias](t, client, "web_source_aliases", map[string]any{"listing_key": "news.example.com", "web_source_id": webSourceID})
}

func TestImportMovesSequencesPastTheCarriedIDs(t *testing.T) {
	client := imported(t)

	for table, carried := range map[string]int64{"feed_entries": 42, "web_source_polls": 7, "web_source_repairs": 3, "web_model_spend": 11} {
		next, err := db.SelectOne[int64](client.Context(), "select nextval(pg_get_serial_sequence(?, 'id'))", table)
		if err != nil {
			t.Fatal(err)
		}
		if next <= carried {
			t.Errorf("%s would hand out id %d next, which the import already used", table, next)
		}
	}
}

func TestImportDropsSessionsCachesAndBookkeepingAndSaysWhy(t *testing.T) {
	client := newClient(t)

	res := client.CommandArgs([]string{"cutover:import", "--from", oldDatabase(t)}).AssertSuccessful()
	for _, want := range []string{
		"oauth_sessions", "readers sign in again",
		"oauth_auth_requests",
		"video_transcripts", "cache",
		"goose_db_version",
		"_litestream_seq", "_litestream_lock", "Litestream",
		"newsletter_messages", "web_sources", "user_settings",
	} {
		res.AssertOutputContains(want)
	}
	for _, table := range []string{"oauth_sessions", "oauth_auth_requests", "sync_runs", "jobs", "cache"} {
		if n := count(t, client, table); n != 0 {
			t.Errorf("%s = %d, want nothing imported", table, n)
		}
	}
}

func TestASecondImportRefusesBecauseTheDatabaseHoldsReaders(t *testing.T) {
	client := imported(t)
	path := oldDatabase(t)

	client.CommandArgs([]string{"cutover:import", "--from", path}).
		AssertFailed().
		AssertErrorOutputContains("already holds 3 users")
	if n := count(t, client, "users"); n != 3 {
		t.Errorf("users = %d after a refused import", n)
	}
	client.CommandArgs([]string{"cutover:import", "--from", path, "--allow-existing-users"}).AssertFailed()
	for table, want := range map[string]int{"users": 3, "feeds": 2, "feed_entries": 2, "newsletter_messages": 2, "web_sources": 1} {
		if n := count(t, client, table); n != want {
			t.Errorf("%s = %d after a colliding import, want %d: one transaction, nothing half-written", table, n, want)
		}
	}
}

func TestAllowExistingUsersImportsBesideReadersWhoAreNotInTheArchive(t *testing.T) {
	client := newClient(t)
	if err := db.Table("users").Insert(client.Context(), db.Values{"did": "did:plc:cutoverearlybird", "created_at": time.Now(), "updated_at": time.Now()}); err != nil {
		t.Fatal(err)
	}
	path := oldDatabase(t)

	client.CommandArgs([]string{"cutover:import", "--from", path}).AssertFailed()
	importOld(t, client, path, "--allow-existing-users")
	if n := count(t, client, "users"); n != 4 {
		t.Errorf("users = %d, want the early reader and the three imported", n)
	}
}

func TestDryRunReportsEverythingAndWritesNothing(t *testing.T) {
	client := newClient(t)

	client.CommandArgs([]string{"cutover:import", "--from", oldDatabase(t), "--dry-run"}).
		AssertSuccessful().
		AssertOutputContains("newsletter_messages").
		AssertErrorOutputContains("Dry run")
	for _, table := range []string{"users", "feeds", "feed_entries", "subscriptions", "saves", "newsletter_addresses", "newsletter_messages", "entry_opens", "web_sources", "web_source_items"} {
		if n := count(t, client, table); n != 0 {
			t.Errorf("%s = %d after a dry run", table, n)
		}
	}
}

func TestImportRefusesAnArchiveWithATableItDoesNotKnow(t *testing.T) {
	client := newClient(t)

	client.CommandArgs([]string{"cutover:import", "--from", oldDatabase(t, `CREATE TABLE reading_streaks (did TEXT, days INTEGER);`)}).
		AssertFailed().
		AssertErrorOutputContains("reading_streaks")
	if n := count(t, client, "users"); n != 0 {
		t.Errorf("users = %d", n)
	}
}

func TestImportRefusesATimestampTheOldAppNeverWrote(t *testing.T) {
	client := newClient(t)

	client.CommandArgs([]string{"cutover:import", "--from", oldDatabase(t, `UPDATE user_saves SET created_at = '19/11/2026' WHERE rkey = '3save';`)}).
		AssertFailed().
		AssertErrorOutputContains("19/11/2026")
	if n := count(t, client, "users"); n != 0 {
		t.Errorf("users = %d after a failed import", n)
	}
}

func TestImportRefusesAnArchiveWithUncheckpointedWrites(t *testing.T) {
	client := newClient(t)
	path := oldDatabase(t)
	if err := writeFile(path+"-wal", "pending"); err != nil {
		t.Fatal(err)
	}

	client.CommandArgs([]string{"cutover:import", "--from", path}).
		AssertFailed().
		AssertErrorOutputContains("-wal")
}

func TestImportNeedsAnArchive(t *testing.T) {
	client := newClient(t)

	client.CommandArgs([]string{"cutover:import"}).AssertFailed().AssertErrorOutputContains("--from")
	client.CommandArgs([]string{"cutover:import", "--from", t.TempDir() + "/missing.db"}).AssertFailed()
}
