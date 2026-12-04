package sync_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/factory"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/events"
	"app/lexicon"
	"app/models"
	"app/standardfeed"
	"app/syncengine"
	"app/tests"
)

func pendingRun(t *testing.T, client *laraveltest.Client, userID int64) string {
	t.Helper()
	ctx := client.Context()
	run := models.SyncRun{UserID: &userID, Kind: models.SyncRunSyncUser, Status: models.SyncRunPending, StartedAt: date.Now(ctx)}
	if err := model.Create(ctx, &run); err != nil {
		t.Fatal(err)
	}
	return run.ID
}

func syncWith(t *testing.T, client *laraveltest.Client, user models.User, engine syncengine.Engine) models.SyncRun {
	t.Helper()
	if engine.Fetch == nil {
		engine.Fetch = noFetch
	}
	id := pendingRun(t, client, user.ID)
	if err := engine.SyncReader(client.Context(), id); err != nil {
		t.Fatal(err)
	}
	return runOf(t, client.Context(), id)
}

func feedURLOf(t *testing.T, ctx context.Context, feedID int64) string {
	t.Helper()
	url, err := db.Table("feeds").WhereEq("id", feedID).Value[string](ctx, "feed_url")
	if err != nil {
		t.Fatal(err)
	}
	return url
}

func TestAnAuthenticatedFullPageLoadReconcilesTheReadersRecords(t *testing.T) {
	client := tests.New(t)
	reader, user, pds := tests.SignIn(t, client)
	feed := newFeedServer(t, "")
	feed.serve(200, rssLinked(feed.URL+"/", ""))
	allowFeeds(client, feed)
	pds.Put(lexicon.Subscription, "3sub", rssRecord(feed.URL+"/feed.xml"))
	pds.Put(lexicon.Save, "3save", saveRecord("https://example.com/post"))

	reader.WithHeader("Accept", "text/html").Get("/about").AssertOK()

	ctx := client.Context()
	subs := readerSubscriptions(t, ctx, user.ID)
	if len(subs) != 1 || feedURLOf(t, ctx, subs["3sub"].FeedID) != feed.URL+"/feed.xml" {
		t.Fatalf("subscriptions = %+v, want the PDS record mirrored on entry (law 1)", subs)
	}
	if saves := readerSaves(t, ctx, user.ID); saves["3save"].ItemURL != "https://example.com/post" {
		t.Fatalf("saves = %+v, want the PDS save mirrored on entry", saves)
	}
	client.AssertDatabaseHas("sync_runs", db.Values{"user_id": user.ID, "kind": models.SyncRunSyncUser, "trigger": "login", "status": models.SyncRunDone})
	if feed.requests() == 0 {
		t.Error("the entry sync did not fetch the newly followed feed")
	}
}

func TestSigningInStartsAReaderSync(t *testing.T) {
	client := tests.New(t)
	_, user, pds := tests.SignIn(t, client)
	pds.Put(lexicon.Save, "3save", saveRecord("https://example.com/post"))

	if err := event.Dispatch(client.Context(), events.ReaderSignedIn{UserID: user.ID}); err != nil {
		t.Fatal(err)
	}

	client.AssertDatabaseHas("sync_runs", db.Values{"user_id": user.ID, "trigger": "login", "status": models.SyncRunDone})
	client.AssertDatabaseHas("saves", db.Values{"user_id": user.ID, "rkey": "3save"})
}

func TestReconciliationInsertsNewRecordsAndDeletesLocalRowsThePDSNoLongerHas(t *testing.T) {
	client := tests.New(t)
	_, user, pds := tests.SignIn(t, client)
	client.Create(factories.Subscription.For("user", &user), func(s *models.Subscription) { s.Rkey = "3old" })
	client.Create(factories.Save.For("user", &user), func(s *models.Save) { s.Rkey = "3gone" })
	pds.Put(lexicon.Subscription, "3new", rssRecord("https://feed.example.com/new"))
	pds.Put(lexicon.Save, "3kept", saveRecord("https://example.com/kept"))

	if run := syncWith(t, client, user, syncengine.Engine{}); run.Status != models.SyncRunDone {
		t.Fatalf("status = %s, want done", run.Status)
	}

	ctx := client.Context()
	if subs := readerSubscriptions(t, ctx, user.ID); len(subs) != 1 || subs["3new"].ID == 0 {
		t.Fatalf("subscriptions = %v, want only 3new", subs)
	}
	if saves := readerSaves(t, ctx, user.ID); len(saves) != 1 || saves["3kept"].ID == 0 {
		t.Fatalf("saves = %v, want only 3kept", saves)
	}
}

func TestReconciliationKeepsPrimaryTagsAndTitle(t *testing.T) {
	client := tests.New(t)
	_, user, pds := tests.SignIn(t, client)
	withMeta := rssRecord("https://feed.example.com/meta")
	withMeta["primary"], withMeta["tags"], withMeta["title"] = true, []any{"tech", "design"}, "Example Publication"
	pds.Put(lexicon.Subscription, "3meta", withMeta)
	pds.Put(lexicon.Subscription, "3bare", rssRecord("https://feed.example.com/bare"))

	syncWith(t, client, user, syncengine.Engine{})

	subs := readerSubscriptions(t, client.Context(), user.ID)
	meta, bare := subs["3meta"], subs["3bare"]
	if !meta.IsPrimary || !slices.Equal(meta.Tags.V, []string{"tech", "design"}) || meta.Title == nil || *meta.Title != "Example Publication" {
		t.Errorf("3meta = %+v, want primary, tags and title from the record", meta)
	}
	if bare.IsPrimary || len(bare.Tags.V) != 0 || bare.Title != nil {
		t.Errorf("3bare = %+v, want no metadata", bare)
	}
}

func TestReconciliationAdoptsAStandardSubscriptionMadeInAnotherApp(t *testing.T) {
	client := tests.New(t)
	_, user, pds := tests.SignIn(t, client)
	pds.Put(standardfeed.CollectionSubscription, "3std", standardRecord(publication))
	var fetched []string

	syncWith(t, client, user, syncengine.Engine{Fetch: func(_ context.Context, url string) error {
		fetched = append(fetched, url)
		return nil
	}})

	ctx := client.Context()
	sub := readerSubscriptions(t, ctx, user.ID)["3std"]
	if sub.Kind != "standardfeed" || sub.SidecarRkey != nil || sub.Title != nil {
		t.Fatalf("subscription = %+v, want an adopted standardfeed row without sidecar", sub)
	}
	client.AssertDatabaseHas("feeds", db.Values{"feed_url": publication, "kind": "standardfeed"})
	if !slices.Equal(fetched, []string{publication}) {
		t.Errorf("fetched = %v, want the newly adopted publication fetched once", fetched)
	}
}

func TestReconciliationJoinsTheSidecarMetadataOntoTheStandardSubscription(t *testing.T) {
	client := tests.New(t)
	_, user, pds := tests.SignIn(t, client)
	sidecar := sidecarRecord(publication, "My Journal")
	sidecar["primary"], sidecar["tags"] = true, []any{"tech"}
	pds.Put(lexicon.Subscription, "3sc", sidecar)
	pds.Put(standardfeed.CollectionSubscription, "3std", standardRecord(publication))

	syncWith(t, client, user, syncengine.Engine{})

	sub := readerSubscriptions(t, client.Context(), user.ID)["3std"]
	if sub.Title == nil || *sub.Title != "My Journal" || !sub.IsPrimary || !slices.Equal(sub.Tags.V, []string{"tech"}) {
		t.Errorf("subscription = %+v, want the sidecar's title, primary and tags", sub)
	}
	if sub.SidecarRkey == nil || *sub.SidecarRkey != "3sc" {
		t.Errorf("sidecar rkey = %v, want 3sc", sub.SidecarRkey)
	}
	if _, ok := pds.Records(lexicon.Subscription)["3sc"]; !ok {
		t.Error("the live sidecar was deleted from the PDS")
	}
}

func TestDuplicateRecordsCollapseOntoTheEarliestRkey(t *testing.T) {
	client := tests.New(t)
	_, user, pds := tests.SignIn(t, client)
	newer := rssRecord("https://feed.example.com/a")
	newer["title"] = "Newer duplicate"
	canonical := rssRecord("https://feed.example.com/a")
	canonical["title"] = "Canonical"
	pds.Put(lexicon.Subscription, "3zzz", newer)
	pds.Put(lexicon.Subscription, "3aaa", canonical)
	pds.Put(standardfeed.CollectionSubscription, "3szz", standardRecord(publication))
	pds.Put(standardfeed.CollectionSubscription, "3saa", standardRecord(publication))

	syncWith(t, client, user, syncengine.Engine{})

	subs := readerSubscriptions(t, client.Context(), user.ID)
	if len(subs) != 2 || subs["3aaa"].Title == nil || *subs["3aaa"].Title != "Canonical" || subs["3saa"].ID == 0 {
		t.Fatalf("subscriptions = %+v, want one row per source under its earliest rkey", subs)
	}
}

func TestARecordRecreatedUnderANewRkeyReplacesItsRow(t *testing.T) {
	client := tests.New(t)
	_, user, pds := tests.SignIn(t, client)
	old := client.Create(factories.Subscription.For("user", &user), func(s *models.Subscription) { s.Rkey = "3old" })
	pds.Put(lexicon.Subscription, "3new", rssRecord(feedURLOf(t, client.Context(), old.FeedID)))
	pds.Put(standardfeed.CollectionSubscription, "3stdm", standardRecord(publication))
	pds.Put(standardfeed.CollectionSubscription, "3stdz", standardRecord(publication))
	if run := syncWith(t, client, user, syncengine.Engine{}); run.Status != models.SyncRunDone {
		t.Fatalf("status = %s, want done", run.Status)
	}
	subs := readerSubscriptions(t, client.Context(), user.ID)
	if len(subs) != 2 || subs["3new"].FeedID != old.FeedID || subs["3stdm"].ID == 0 {
		t.Fatalf("subscriptions = %+v, want 3new for the old feed and the canonical 3stdm", subs)
	}

	pds.Put(standardfeed.CollectionSubscription, "3stda", standardRecord(publication))
	if run := syncWith(t, client, user, syncengine.Engine{}); run.Status != models.SyncRunDone {
		t.Fatalf("status = %s, want done", run.Status)
	}
	subs = readerSubscriptions(t, client.Context(), user.ID)
	if _, stale := subs["3stdm"]; stale || subs["3stda"].ID == 0 {
		t.Fatalf("subscriptions = %+v, want the earlier 3stda to replace 3stdm", subs)
	}
}

func TestTheRSSAndStandardfeedPassesNeverDeleteEachOthersRows(t *testing.T) {
	client := tests.New(t)
	_, user, pds := tests.SignIn(t, client)
	pds.Put(lexicon.Subscription, "3rss", rssRecord("https://feed.example.com/a"))
	pds.Put(standardfeed.CollectionSubscription, "3std", standardRecord(publication))
	syncWith(t, client, user, syncengine.Engine{})

	removeRecord(t, pds, lexicon.Subscription, "3rss")
	syncWith(t, client, user, syncengine.Engine{})
	subs := readerSubscriptions(t, client.Context(), user.ID)
	if len(subs) != 1 || subs["3std"].Kind != "standardfeed" {
		t.Fatalf("subscriptions = %+v, want only the standardfeed row once the rss record is gone", subs)
	}

	pds.Put(lexicon.Subscription, "3rss", rssRecord("https://feed.example.com/a"))
	removeRecord(t, pds, standardfeed.CollectionSubscription, "3std")
	syncWith(t, client, user, syncengine.Engine{})
	subs = readerSubscriptions(t, client.Context(), user.ID)
	if len(subs) != 1 || subs["3rss"].Kind != "rss" {
		t.Fatalf("subscriptions = %+v, want only the rss row once the standard record is gone", subs)
	}
}

func TestAnOrphanedOrOlderDuplicateSidecarIsDeletedFromThePDS(t *testing.T) {
	client := tests.New(t)
	_, user, pds := tests.SignIn(t, client)
	other := "at://did:plc:publisher/site.standard.publication/3other"
	pds.Put(lexicon.Subscription, "3orphan", sidecarRecord(other, "Orphan"))
	pds.Put(lexicon.Subscription, "3aaa", sidecarRecord(publication, "Old Title"))
	pds.Put(lexicon.Subscription, "3zzz", sidecarRecord(publication, "New Title"))
	pds.Put(standardfeed.CollectionSubscription, "3std", standardRecord(publication))

	syncWith(t, client, user, syncengine.Engine{})

	records := pds.Records(lexicon.Subscription)
	if _, ok := records["3orphan"]; ok {
		t.Error("the orphaned sidecar is still in the PDS")
	}
	if _, ok := records["3aaa"]; ok {
		t.Error("the older duplicate sidecar is still in the PDS")
	}
	if _, ok := records["3zzz"]; !ok {
		t.Error("the newest sidecar was deleted")
	}
	sub := readerSubscriptions(t, client.Context(), user.ID)["3std"]
	if sub.Title == nil || *sub.Title != "New Title" || sub.SidecarRkey == nil || *sub.SidecarRkey != "3zzz" {
		t.Errorf("subscription = %+v, want the newest sidecar's metadata so the latest edit survives a sync and edit race", sub)
	}
}

func TestAFailedSidecarCleanupIsRetriedOnTheNextSync(t *testing.T) {
	client := tests.New(t)
	_, user, pds := tests.SignIn(t, client)
	pds.Put(lexicon.Subscription, "3orphan", sidecarRecord(publication, "Orphan"))
	repo := newHookedRepo()
	repo.deleteFailure["3orphan"] = 1

	syncWith(t, client, user, syncengine.Engine{PDS: repo})
	if _, ok := pds.Records(lexicon.Subscription)["3orphan"]; !ok {
		t.Fatal("setup: the first cleanup should have failed")
	}
	syncWith(t, client, user, syncengine.Engine{PDS: repo})
	if _, ok := pds.Records(lexicon.Subscription)["3orphan"]; ok || len(repo.deletes) != 2 {
		t.Fatalf("deletes = %v, want the orphan retried and removed", repo.deletes)
	}
}

func TestAListingErrorFailsTheSyncBeforeAnyLocalDelete(t *testing.T) {
	for _, collection := range []string{lexicon.Subscription, standardfeed.CollectionSubscription, lexicon.Save} {
		t.Run(collection, func(t *testing.T) {
			client := tests.New(t)
			_, user, _ := tests.SignIn(t, client)
			client.Create(factories.Subscription.For("user", &user))
			client.Create(factories.Subscription.For("user", &user), func(s *models.Subscription) { s.Kind = "standardfeed" })
			client.Create(factories.Save.For("user", &user))
			repo := newHookedRepo()
			repo.listErr[syntaxNSID(collection)] = errors.New("pds down")

			if run := syncWith(t, client, user, syncengine.Engine{PDS: repo}); run.Status != models.SyncRunFailed {
				t.Fatalf("status = %s, want failed", run.Status)
			}
			ctx := client.Context()
			kept := len(readerSubscriptions(t, ctx, user.ID)) == 2
			if collection == lexicon.Save {
				kept = len(readerSaves(t, ctx, user.ID)) == 1
			}
			if !kept {
				t.Fatal("a pass whose listing failed deleted local rows: a transient PDS error must not wipe local sources")
			}
		})
	}
}

func TestReconciliationListsEachRetainedCollectionOnce(t *testing.T) {
	client := tests.New(t)
	_, user, _ := tests.SignIn(t, client)
	repo := newHookedRepo()

	syncWith(t, client, user, syncengine.Engine{PDS: repo})

	for _, collection := range []string{lexicon.Subscription, standardfeed.CollectionSubscription, lexicon.Save} {
		if got := repo.calls(syntaxNSID(collection)); got != 1 {
			t.Errorf("%s listed %d times, want 1", collection, got)
		}
	}
}

func TestASaveKeepsItsRecordsLenientCreatedAt(t *testing.T) {
	client := tests.New(t)
	_, user, pds := tests.SignIn(t, client)
	record := saveRecord("https://example.com/post")
	record["createdAt"] = "2026-11-02T09:30:00"
	pds.Put(lexicon.Save, "3save", record)
	dated := saveRecord("https://example.com/dated")
	dated["feedUrl"], dated["tags"] = "https://example.com/feed.xml", []any{"later"}
	pds.Put(lexicon.Save, "3dated", dated)

	syncWith(t, client, user, syncengine.Engine{})

	saves := readerSaves(t, client.Context(), user.ID)
	if got := saves["3save"].CreatedAt.Format("2006-01-02T15:04:05Z"); got != "2026-11-02T09:30:00Z" {
		t.Errorf("created_at = %s, want the record's createdAt read as UTC", got)
	}
	if got := saves["3dated"]; got.CreatedAt.Format("2006-01-02T15:04:05Z") != "2026-11-01T08:00:00Z" || got.FeedURL == nil || *got.FeedURL != "https://example.com/feed.xml" || !slices.Equal(got.Tags.V, []string{"later"}) {
		t.Errorf("3dated = %+v, want the record's createdAt, feedUrl and tags", got)
	}
}

func TestASaveRecreatedUnderANewRkeyConverges(t *testing.T) {
	client := tests.New(t)
	_, user, pds := tests.SignIn(t, client)
	client.Create(factories.Save.For("user", &user).State(func(_ *factory.Faker, s *models.Save) {
		s.Rkey, s.ItemURL = "3old", "https://example.com/post"
	}))
	pds.Put(lexicon.Save, "3new", saveRecord("https://example.com/post"))

	if run := syncWith(t, client, user, syncengine.Engine{}); run.Status != models.SyncRunDone {
		t.Fatalf("status = %s, want done: the stale row must leave before the new rkey takes its item URL", run.Status)
	}
	if saves := readerSaves(t, client.Context(), user.ID); len(saves) != 1 || saves["3new"].ID == 0 {
		t.Fatalf("saves = %+v, want only 3new", saves)
	}
}
