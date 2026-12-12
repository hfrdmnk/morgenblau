package sync_test

import (
	"net/http"
	"slices"
	"testing"

	"go.laravel.com/eventtest"
	"go.laravel.com/model"
	"go.laravel.com/queuetest"

	"app/events"
	"app/lexicon"
	"app/models"
	"app/standardfeed"
	"app/syncengine"
	"app/tests"
)

func TestAPrivateReadersSyncMirrorsTheirSpace(t *testing.T) {
	client := tests.New(t)
	_, user, pds := tests.SignIn(t, client, func(u *models.User) { u.Storage = new(models.StoragePrivate) })
	pds.SupportSpaces()
	pds.PutSpace(lexicon.Subscription, "3new", rssRecord("https://feed.example.com/new"))
	pds.PutSpace(lexicon.Save, "3kept", saveRecord("https://example.com/kept"))
	pds.Put(lexicon.Save, "3public", saveRecord("https://example.com/public"))

	if run := syncWith(t, client, user, syncengine.Engine{}); run.Status != models.SyncRunDone {
		t.Fatalf("status = %s, want done", run.Status)
	}

	ctx := client.Context()
	if subs := readerSubscriptions(t, ctx, user.ID); len(subs) != 1 || subs["3new"].ID == 0 {
		t.Errorf("subscriptions = %v, want 3new from the space", subs)
	}
	if saves := readerSaves(t, ctx, user.ID); len(saves) != 1 || saves["3kept"].ID == 0 {
		t.Errorf("saves = %v, want only 3kept from the space", saves)
	}
}

func TestASyncMakesAPublicReaderPrivateOnceTheirHostKeepsDataPrivate(t *testing.T) {
	client := tests.New(t)
	_, user, pds := tests.SignIn(t, client, func(u *models.User) { u.Storage = new(models.StoragePublic) })
	pds.SupportSpaces()

	if run := syncWith(t, client, user, syncengine.Engine{}); run.Status != models.SyncRunDone {
		t.Fatalf("status = %s, want done", run.Status)
	}

	fresh, err := model.Find[models.User](client.Context(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Storage == nil || *fresh.Storage != models.StoragePrivate || !pds.HasSpace() {
		t.Errorf("storage = %v, space = %v; want a reader without public records private, with their space created", fresh.Storage, pds.HasSpace())
	}
}

func TestASyncNeverMakesAPrivateReaderPublic(t *testing.T) {
	for host, prepare := range map[string]func(*tests.PDS){
		"space methods not implemented": func(*tests.PDS) {},
		"space permission missing":      (*tests.PDS).DenySpaces,
	} {
		t.Run(host, func(t *testing.T) {
			client := tests.New(t)
			_, user, pds := tests.SignIn(t, client, func(u *models.User) { u.Storage = new(models.StoragePrivate) })
			prepare(pds)
			pds.Put(lexicon.Save, "3public", saveRecord("https://example.com/public"))

			if run := syncWith(t, client, user, syncengine.Engine{}); run.Status != models.SyncRunFailed {
				t.Errorf("status = %s, want failed while the space is unreachable", run.Status)
			}

			fresh, err := model.Find[models.User](client.Context(), user.ID)
			if err != nil {
				t.Fatal(err)
			}
			if fresh.Storage == nil || *fresh.Storage != models.StoragePrivate {
				t.Errorf("storage = %v, want it to stay private", fresh.Storage)
			}
			if saves := readerSaves(t, client.Context(), user.ID); len(saves) != 0 {
				t.Errorf("saves = %v, want none mirrored from the public repository", saves)
			}
			for _, commit := range pds.Commits() {
				t.Errorf("%s reached the PDS during a failed private sync", commit.Method)
			}
		})
	}
}

func TestAHalfLandedRemovalOfACustomizedFollowAsksForTheRepairSync(t *testing.T) {
	client := tests.New(t)
	queuetest.New(client)
	reader, user, host := tests.SignIn(t, client, func(u *models.User) { u.Storage = new(models.StoragePrivate) })
	host.KeepPrivate()
	host.Put(standardfeed.CollectionSubscription, "3std", standardRecord(publication))
	host.PutSpace(lexicon.Subscription, "3side", sidecarRecord(publication, "Example Publication"))
	if run := syncWith(t, client, user, syncengine.Engine{}); run.Status != models.SyncRunDone {
		t.Fatalf("status = %s, want done", run.Status)
	}
	host.RefuseCommitsAfter(1, http.StatusInternalServerError)
	dispatched := eventtest.New(client, eventtest.Only(events.ReaderNeedsSync{}))

	res := tests.InertiaJSON(t, reader.WithoutRedirects().From("http://localhost/sources"), http.MethodDelete, "/sources/3std", nil)

	if len(tests.SessionErrors(res)) == 0 {
		t.Errorf("response = %d %s, want a reported failure", res.Status, res.Body)
	}
	if follows := host.Records(standardfeed.CollectionSubscription); len(follows) != 0 {
		t.Fatalf("public follows = %v, want the first commit to have removed the follow", follows)
	}
	assertRepairAsked(t, dispatched)

	host.RefuseCommitsAfter(0, 0)
	if run := syncWith(t, client, user, syncengine.Engine{}); run.Status != models.SyncRunDone {
		t.Fatalf("status = %s, want done", run.Status)
	}
	if subs := readerSubscriptions(t, client.Context(), user.ID); len(subs) != 0 {
		t.Errorf("subscriptions = %v, want the removed publication gone from the index", subs)
	}
	if left := host.SpaceRecords(lexicon.Subscription); len(left) != 0 {
		t.Errorf("space = %v, want the orphaned metadata removed", left)
	}
}

func assertRepairAsked(t *testing.T, dispatched *eventtest.Fake) {
	t.Helper()
	if !slices.ContainsFunc(dispatched.Dispatched[events.ReaderNeedsSync](), func(e events.ReaderNeedsSync) bool { return e.Trigger == events.SyncRepair }) {
		t.Errorf("dispatched = %v, want a repair sync after the half-landed write", dispatched.Dispatched[events.ReaderNeedsSync]())
	}
}

func methodsOf(commits []tests.Commit) []string {
	methods := make([]string, 0, len(commits))
	for _, commit := range commits {
		methods = append(methods, commit.Method)
	}
	return methods
}

func TestAFailedCustomizedFollowLeavesOnlyAPrivateOrphanThatTheSyncRemoves(t *testing.T) {
	client := tests.New(t)
	queuetest.New(client)
	reader, user, host := tests.SignIn(t, client)
	host.KeepPrivate()
	host.RefuseCommitsAfter(1, http.StatusInternalServerError)
	dispatched := eventtest.New(client, eventtest.Only(events.ReaderNeedsSync{}))

	res := tests.InertiaJSON(t, reader.WithoutRedirects().From("http://localhost/sources"), http.MethodPost, "/sources", map[string]any{"publication": publication, "title": "Example Publication"})

	if len(tests.SessionErrors(res)) == 0 {
		t.Errorf("response = %d %s, want a reported failure", res.Status, res.Body)
	}
	if got := methodsOf(host.Commits()); !slices.Equal(got, []string{"com.atproto.space.applyWrites", "com.atproto.repo.applyWrites"}) {
		t.Fatalf("commits = %v, want the metadata in the space first, then the public follow", got)
	}
	if follows := host.Records(standardfeed.CollectionSubscription); len(follows) != 0 {
		t.Errorf("public follows = %v, want none after the refused second commit", follows)
	}
	if orphans := host.SpaceRecords(lexicon.Subscription); len(orphans) != 1 {
		t.Fatalf("space = %v, want only the orphaned metadata", orphans)
	}
	if subs := readerSubscriptions(t, client.Context(), user.ID); len(subs) != 0 {
		t.Errorf("subscriptions = %v, want none mirrored", subs)
	}
	assertRepairAsked(t, dispatched)

	host.RefuseCommitsAfter(0, 0)
	if run := syncWith(t, client, user, syncengine.Engine{}); run.Status != models.SyncRunDone {
		t.Fatalf("status = %s, want done", run.Status)
	}
	if orphans := host.SpaceRecords(lexicon.Subscription); len(orphans) != 0 {
		t.Errorf("space = %v, want the sync to remove the orphan", orphans)
	}
}

func TestTheDigestSaysWhenASyncCouldNotSettleWhereTheReadersRecordsGo(t *testing.T) {
	client := tests.New(t)
	reader, user, pds := tests.SignIn(t, client)
	pds.BreakSpaceMethod("com.atproto.space.getSpace", true)
	pds.Put(lexicon.Save, "3public", saveRecord("https://example.com/public"))
	storageCheckFailed := func() any {
		t.Helper()
		return reader.Get("/").AssertOK().LoadDeferredProps().Prop[map[string]any]("digest")["storageCheckFailed"]
	}

	if run := syncWith(t, client, user, syncengine.Engine{}); run.Status != models.SyncRunFailed {
		t.Fatalf("status = %s, want failed while the host cannot settle the reader's storage", run.Status)
	}
	if got := storageCheckFailed(); got != true {
		t.Errorf("storageCheckFailed = %v after the failed sync, want true", got)
	}
	if saves := readerSaves(t, client.Context(), user.ID); len(saves) != 0 {
		t.Errorf("saves = %v, want nothing mirrored before the reader's storage is settled", saves)
	}

	pds.BreakSpaceMethod("com.atproto.space.getSpace", false)
	retry := pendingRun(t, client, user.ID)
	if got := storageCheckFailed(); got != false {
		t.Errorf("storageCheckFailed = %v while the retry runs, want false", got)
	}
	if err := (syncengine.Engine{Fetch: noFetch}).SyncReader(client.Context(), retry); err != nil {
		t.Fatal(err)
	}
	if run := runOf(t, client.Context(), retry); run.Status != models.SyncRunDone {
		t.Fatalf("retry status = %s, want done when the host answers", run.Status)
	}
	if got := storageCheckFailed(); got != false {
		t.Errorf("storageCheckFailed = %v after the retry, want false", got)
	}
}
