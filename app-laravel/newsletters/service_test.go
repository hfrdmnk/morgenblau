package newsletters_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"app/database/factories"
	"app/newsletters"
)

func TestAddressIsProvisionedOnceStableAndOwnerScoped(t *testing.T) {
	client, ctx := newClient(t)
	alice := client.Create(factories.User)
	bob := client.Create(factories.User)

	if _, err := newsletters.Address(ctx, alice.ID); !errors.Is(err, newsletters.ErrNotFound) {
		t.Fatalf("Address before provisioning error = %v, want ErrNotFound", err)
	}
	first, err := newsletters.ProvisionAddress(ctx, alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	again, err := newsletters.ProvisionAddress(ctx, alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	other, err := newsletters.ProvisionAddress(ctx, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if first != again || first == other || !strings.HasSuffix(first, "@news.example") {
		t.Fatalf("addresses = %q, %q, %q", first, again, other)
	}
}

func TestProvisionAddressRetriesTakenWords(t *testing.T) {
	client, ctx := newClient(t)
	restore := newsletters.UseLocalParts("quiet-goose-meadow")
	first, _ := newReader(t, client)
	restore()
	restore = newsletters.UseLocalParts("quiet-goose-meadow", "bright-wren-valley")
	defer restore()
	second := client.Create(factories.User)

	address, err := newsletters.ProvisionAddress(ctx, second.ID)
	if err != nil || address != "bright-wren-valley@news.example" {
		t.Fatalf("address = %q, %v", address, err)
	}
	kept, err := newsletters.Address(ctx, first.ID)
	if err != nil || kept != "quiet-goose-meadow@news.example" {
		t.Fatalf("collision changed the existing owner: %q, %v", kept, err)
	}
}

func TestAddressIsUnavailableWithoutDeliveryConfigured(t *testing.T) {
	client, ctx := newClient(t)
	setConfig(client, newsletters.Config{Domain: "news.example"})
	user := client.Create(factories.User)
	if _, err := newsletters.ProvisionAddress(ctx, user.ID); !errors.Is(err, newsletters.ErrUnavailable) {
		t.Fatalf("error = %v, want ErrUnavailable without a webhook secret", err)
	}
	if got := count(t, ctx, "newsletter_addresses"); got != 0 {
		t.Fatalf("addresses = %d, want none", got)
	}
}

func TestFindSourceReadsOnlyRequestedSourceAndIncludesItsStats(t *testing.T) {
	client, ctx := newClient(t)
	alice := client.Create(factories.User)
	target := seedSource(t, ctx, alice.ID, "target", newsletters.SourceActive)
	other := seedSource(t, ctx, alice.ID, "other", newsletters.SourceActive)
	recent := seedMessage(t, ctx, alice.ID, target, "recent", testNow.Add(-time.Hour))
	seedMessage(t, ctx, alice.ID, target, "older", testNow.AddDate(0, 0, -35))
	seedMessage(t, ctx, alice.ID, other, "unrelated", testNow)
	if _, err := newsletters.SaveMessage(ctx, alice.ID, recent); err != nil {
		t.Fatal(err)
	}

	source, err := newsletters.FindSource(ctx, alice.ID, target)
	if err != nil {
		t.Fatal(err)
	}
	if source.ID != target || source.IssueCount != 2 || source.SavedByYou != 1 || source.LatestEntrySlug != strings.ToLower(recent) {
		t.Fatalf("source = %+v", source)
	}
	empty := seedSource(t, ctx, alice.ID, "empty", newsletters.SourceActive)
	if source, err := newsletters.FindSource(ctx, alice.ID, empty); err != nil || source.LatestEntrySlug != "" || source.Frequency != "noPosts" {
		t.Fatalf("empty source = %+v, %v", source, err)
	}
}

func TestStopRetainsSavedIssueAndUnsaveDeletesIt(t *testing.T) {
	client, ctx := newClient(t)
	alice := client.Create(factories.User)
	source := seedSource(t, ctx, alice.ID, "source-a", newsletters.SourceActive)
	saved := seedMessage(t, ctx, alice.ID, source, "saved", testNow)
	unsaved := seedMessage(t, ctx, alice.ID, source, "unsaved", testNow)
	saveID, err := newsletters.SaveMessage(ctx, alice.ID, saved)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{saved, unsaved} {
		if err := newsletters.MarkOpened(ctx, alice.ID, id); err != nil {
			t.Fatal(err)
		}
	}

	stopped, err := newsletters.StopSource(ctx, alice.ID, source)
	if err != nil {
		t.Fatal(err)
	}
	if stopped.Status != newsletters.SourceStopped || stopped.IssueCount != 1 || stopped.SavedByYou != 1 {
		t.Fatalf("stopped = %+v", stopped)
	}
	if got := count(t, ctx, "entry_opens"); got != 1 {
		t.Fatalf("opens after stop = %d, want only the saved issue's", got)
	}
	if err := newsletters.DeleteSave(ctx, alice.ID, saveID); err != nil {
		t.Fatal(err)
	}
	if got := count(t, ctx, "newsletter_messages"); got != 0 {
		t.Fatalf("messages after unsave = %d, want 0", got)
	}
	if got := count(t, ctx, "entry_opens"); got != 0 {
		t.Fatalf("opens after unsave = %d, want the deleted message to take its open with it", got)
	}
}

func TestUpdateSourceChangesOnlyTheFieldsItNames(t *testing.T) {
	client, ctx := newClient(t)
	alice := client.Create(factories.User)
	id := seedSource(t, ctx, alice.ID, "source-a", newsletters.SourceActive)
	primary, tags := true, []string{"weekly"}
	if _, err := newsletters.UpdateSource(ctx, alice.ID, id, newsletters.SourcePatch{Primary: &primary, Tags: &tags}); err != nil {
		t.Fatal(err)
	}
	title := "  Example Letter  "
	renamed, err := newsletters.UpdateSource(ctx, alice.ID, id, newsletters.SourcePatch{Title: &title})
	if err != nil || renamed.Title != "Example Letter" || !renamed.Primary || strings.Join(renamed.Tags, ",") != "weekly" {
		t.Fatalf("after rename = %+v, %v", renamed, err)
	}
	accented := strings.Repeat("é", 64)
	retag := []string{"design", accented, "Design"}
	retagged, err := newsletters.UpdateSource(ctx, alice.ID, id, newsletters.SourcePatch{Tags: &retag})
	if err != nil || retagged.Title != "Example Letter" || strings.Join(retagged.Tags, ",") != "design,"+accented {
		t.Fatalf("after retag = %+v, %v", retagged, err)
	}
}

func TestUpdateSourceRejectsInvalidFieldsWithoutChangingAnything(t *testing.T) {
	client, ctx := newClient(t)
	alice := client.Create(factories.User)
	bob := client.Create(factories.User)
	id := seedSource(t, ctx, alice.ID, "source-a", newsletters.SourceActive)
	blank, tooLong, empty := "   ", []string{strings.Repeat("a", 65)}, []string{" "}
	for name, patch := range map[string]newsletters.SourcePatch{
		"blank title": {Title: &blank},
		"long tag":    {Tags: &tooLong},
		"empty tag":   {Tags: &empty},
	} {
		if _, err := newsletters.UpdateSource(ctx, alice.ID, id, patch); !errors.Is(err, newsletters.ErrInvalid) {
			t.Errorf("%s: error = %v, want ErrInvalid", name, err)
		}
	}
	title := "Example Letter"
	if _, err := newsletters.UpdateSource(ctx, bob.ID, id, newsletters.SourcePatch{Title: &title}); !errors.Is(err, newsletters.ErrNotFound) {
		t.Errorf("other owner: error = %v, want ErrNotFound", err)
	}
	source, err := newsletters.FindSource(ctx, alice.ID, id)
	if err != nil || source.Title != "source-a" || len(source.Tags) != 0 {
		t.Fatalf("source changed = %+v, %v", source, err)
	}
}

func TestMoveMessageNeedsExactlyOneActiveDestination(t *testing.T) {
	client, ctx := newClient(t)
	alice := client.Create(factories.User)
	source := seedSource(t, ctx, alice.ID, "source-a", newsletters.SourceActive)
	stopped := seedSource(t, ctx, alice.ID, "stopped", newsletters.SourceStopped)
	active := seedSource(t, ctx, alice.ID, "active", newsletters.SourceActive)
	message := seedMessage(t, ctx, alice.ID, source, "move", testNow)

	for name, target := range map[string]newsletters.MoveTarget{
		"neither":        {},
		"both":           {SourceID: active, NewSourceTitle: "Example"},
		"stopped target": {SourceID: stopped},
	} {
		if _, err := newsletters.MoveMessage(ctx, alice.ID, message, target); !errors.Is(err, newsletters.ErrInvalid) {
			t.Errorf("%s: error = %v, want ErrInvalid", name, err)
		}
	}
	moved, err := newsletters.MoveMessage(ctx, alice.ID, message, newsletters.MoveTarget{SourceID: active})
	if err != nil || moved.ID != active || moved.IssueCount != 1 {
		t.Fatalf("moved = %+v, %v", moved, err)
	}
	created, err := newsletters.MoveMessage(ctx, alice.ID, message, newsletters.MoveTarget{NewSourceTitle: "Filed manually"})
	if err != nil || created.Title != "Filed manually" || created.IssueCount != 1 {
		t.Fatalf("created = %+v, %v", created, err)
	}
}

func TestDigestBoundsIncludeFractionalMidnightAndExcludeNextDayAndStoppedSources(t *testing.T) {
	client, ctx := newClient(t)
	alice := client.Create(factories.User)
	source := seedSource(t, ctx, alice.ID, "source-a", newsletters.SourceActive)
	stopped := seedSource(t, ctx, alice.ID, "stopped", newsletters.SourceStopped)
	start := time.Date(2026, 9, 20, 0, 0, 0, 0, time.UTC)
	midnight := seedMessage(t, ctx, alice.ID, source, "midnight", start)
	fraction := seedMessage(t, ctx, alice.ID, source, "fraction", start.Add(500*time.Millisecond))
	seedMessage(t, ctx, alice.ID, source, "next", start.Add(24*time.Hour))
	seedMessage(t, ctx, alice.ID, stopped, "kept", start.Add(time.Hour))

	items, err := newsletters.DigestEntries(ctx, alice.ID, start, start.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].ID != fraction || items[1].ID != midnight {
		t.Fatalf("digest items = %+v", items)
	}
	if _, err := newsletters.DigestEntries(ctx, alice.ID, time.Time{}, time.Time{}); !errors.Is(err, newsletters.ErrInvalid) {
		t.Fatalf("digest without bounds error = %v, want ErrInvalid", err)
	}
}

func TestCatchupEntriesCarryTheirSourcesRhythmAndTheOwnersOpens(t *testing.T) {
	client, ctx := newClient(t)
	alice := client.Create(factories.User)
	bob := client.Create(factories.User)
	start := testNow.Add(-7 * 24 * time.Hour)
	source := seedSource(t, ctx, alice.ID, "source-a", newsletters.SourceActive)
	seedMessage(t, ctx, alice.ID, source, "old", testNow.Add(-40*24*time.Hour))
	recent := seedMessage(t, ctx, alice.ID, source, "recent", testNow.Add(-2*24*time.Hour))
	latest := seedMessage(t, ctx, alice.ID, source, "latest", testNow.Add(-time.Hour))
	bobs := seedMessage(t, ctx, bob.ID, seedSource(t, ctx, bob.ID, "source-b", newsletters.SourceActive), "bob", testNow.Add(-time.Hour))

	if err := newsletters.MarkOpened(ctx, alice.ID, recent); err != nil {
		t.Fatal(err)
	}
	if err := newsletters.MarkOpened(ctx, alice.ID, bobs); !errors.Is(err, newsletters.ErrNotFound) {
		t.Fatalf("opening another owner's message error = %v, want ErrNotFound", err)
	}

	sameMoment, err := newsletters.CatchupEntries(ctx, alice.ID, start, testNow, testNow.Add(-30*24*time.Hour))
	if err != nil || len(sameMoment) != 2 || sameMoment[1].Opened {
		t.Fatalf("catch-up ending at the open = %+v, %v; the open must not count yet", sameMoment, err)
	}
	items, err := newsletters.CatchupEntries(ctx, alice.ID, start, testNow.Add(time.Second), testNow.Add(-30*24*time.Hour))
	if err != nil || len(items) != 2 || items[0].ID != latest || items[1].ID != recent {
		t.Fatalf("catch-up items = %+v, %v", items, err)
	}
	if items[0].Opened || !items[1].Opened {
		t.Errorf("opened = latest %v, recent %v; want only recent", items[0].Opened, items[1].Opened)
	}
	if items[0].PreviousReceivedAt == nil || !items[0].PreviousReceivedAt.Equal(items[1].PublishedAt) {
		t.Errorf("latest previous = %v, want the recent issue", items[0].PreviousReceivedAt)
	}
	if items[1].PreviousReceivedAt == nil || !items[1].PreviousReceivedAt.Equal(testNow.Add(-40*24*time.Hour)) {
		t.Errorf("recent previous = %v, want the old issue outside the window", items[1].PreviousReceivedAt)
	}
	if items[0].RecentCount != 2 || items[0].SourceID != source {
		t.Errorf("recent count = %d, source %q", items[0].RecentCount, items[0].SourceID)
	}
}

func TestRemoteImagePermissionIsRememberedPerMessage(t *testing.T) {
	client, ctx := newClient(t)
	alice := client.Create(factories.User)
	source := seedSource(t, ctx, alice.ID, "source-a", newsletters.SourceActive)
	allowed := seedMessage(t, ctx, alice.ID, source, "images", testNow)
	other := seedMessage(t, ctx, alice.ID, source, "other", testNow)

	before, err := newsletters.MessageBySlug(ctx, alice.ID, strings.ToLower(allowed))
	if err != nil || *before.Body != "<p>blocked</p>" || !before.Newsletter.HasBlockedRemoteImages {
		t.Fatalf("before consent = %+v, %v", before, err)
	}
	entry, err := newsletters.AllowRemoteImages(ctx, alice.ID, allowed)
	if err != nil || !entry.Newsletter.RemoteImagesAllowed || entry.Newsletter.HasBlockedRemoteImages || *entry.Body != "<p>remote</p>" {
		t.Fatalf("after consent = %+v, %v", entry, err)
	}
	again, err := newsletters.MessageBySlug(ctx, alice.ID, strings.ToLower(allowed))
	if err != nil || *again.Body != "<p>remote</p>" {
		t.Fatalf("remembered = %+v, %v", again, err)
	}
	untouched, err := newsletters.MessageBySlug(ctx, alice.ID, strings.ToLower(other))
	if err != nil || untouched.Newsletter.RemoteImagesAllowed || *untouched.Body != "<p>blocked</p>" {
		t.Fatalf("other message after consent elsewhere = %+v, %v", untouched, err)
	}
}

func TestSaveTagsStayWithTheOwnersSaveAndReachTheReader(t *testing.T) {
	client, ctx := newClient(t)
	alice := client.Create(factories.User)
	bob := client.Create(factories.User)
	source := seedSource(t, ctx, alice.ID, "source-a", newsletters.SourceActive)
	message := seedMessage(t, ctx, alice.ID, source, "saved", testNow)
	saveID, err := newsletters.SaveMessage(ctx, alice.ID, message)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := newsletters.SaveMessage(ctx, alice.ID, message); err != nil || again != saveID {
		t.Fatalf("saving twice = %q, %v; want the same save", again, err)
	}

	got, err := newsletters.SetSaveTags(ctx, alice.ID, saveID, []string{" read-later ", "Read-Later", "design"})
	if err != nil || strings.Join(got, ",") != "read-later,design" {
		t.Fatalf("tags = %v, %v", got, err)
	}
	entry, err := newsletters.MessageBySlug(ctx, alice.ID, strings.ToLower(message))
	if err != nil || entry.SavedState == nil || entry.SavedState.ID != saveID || strings.Join(entry.SavedState.Tags, ",") != "read-later,design" {
		t.Fatalf("entry saved state = %+v, %v", entry.SavedState, err)
	}
	items, err := newsletters.Saves(ctx, alice.ID)
	if err != nil || len(items) != 1 || items[0].Source.ID != source || items[0].Text != "body" || strings.Join(items[0].Tags, ",") != "read-later,design" {
		t.Fatalf("saves = %+v, %v", items, err)
	}
	if all, err := newsletters.SaveTags(ctx, alice.ID); err != nil || strings.Join(all, ",") != "read-later,design" {
		t.Fatalf("save tags = %v, %v", all, err)
	}
	if _, err := newsletters.SetSaveTags(ctx, bob.ID, saveID, []string{"x"}); !errors.Is(err, newsletters.ErrNotFound) {
		t.Errorf("another reader's save: err = %v, want ErrNotFound", err)
	}
	eleven := make([]string, 11)
	for i := range eleven {
		eleven[i] = strings.Repeat("t", i+1)
	}
	if _, err := newsletters.SetSaveTags(ctx, alice.ID, saveID, eleven); !errors.Is(err, newsletters.ErrInvalid) {
		t.Errorf("eleven tags: err = %v, want ErrInvalid", err)
	}
	if got, err := newsletters.SetSaveTags(ctx, alice.ID, saveID, nil); err != nil || len(got) != 0 {
		t.Errorf("clearing tags = %v, %v", got, err)
	}
	if all, err := newsletters.SaveTags(ctx, alice.ID); err != nil || len(all) != 0 {
		t.Errorf("save tags after clearing = %v, %v", all, err)
	}
}

func TestActiveSourcesByOwnerCountsEveryReader(t *testing.T) {
	client, ctx := newClient(t)
	alice := client.Create(factories.User)
	bob := client.Create(factories.User)
	seedSource(t, ctx, alice.ID, "one", newsletters.SourceActive)
	seedSource(t, ctx, alice.ID, "two", newsletters.SourceActive)
	seedSource(t, ctx, alice.ID, "three", newsletters.SourceStopped)
	seedSource(t, ctx, bob.ID, "four", newsletters.SourceActive)

	counts, err := newsletters.ActiveSourcesByOwner(ctx)
	if err != nil || counts[alice.ID] != 2 || counts[bob.ID] != 1 {
		t.Fatalf("counts = %v, %v", counts, err)
	}
}

func TestTagLimitsMatchTheSubscriptionAndSaveLexicons(t *testing.T) {
	for _, record := range []string{"subscription", "save"} {
		raw, err := os.ReadFile(filepath.Join("..", "lexicons", "blue", "morgen", "feed", record+".json"))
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
		if tags.MaxLength != newsletters.MaxSaveTags || tags.Items.MaxGraphemes != newsletters.MaxTagLength {
			t.Errorf("%s tags allow %d of %d graphemes, newsletters allow %d of %d: newsletter sources and saves take the same tags as feed subscriptions and URL saves", record, tags.MaxLength, tags.Items.MaxGraphemes, newsletters.MaxSaveTags, newsletters.MaxTagLength)
		}
	}
}
