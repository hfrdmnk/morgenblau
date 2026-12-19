package sync_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/factory"
	"go.laravel.com/model"

	"app/database/factories"
	"app/lexicon"
	"app/models"
	"app/standardfeed"
	"app/syncengine"
	"app/tests"
)

func TestAStaleSubscriptionListingKeepsMirrorWritesInBothPasses(t *testing.T) {
	for _, listing := range []string{"remote record missing", "remote metadata is stale"} {
		t.Run(listing, func(t *testing.T) {
			client := tests.New(t)
			client.FreezeSecond()
			_, user, pds := tests.SignIn(t, client)
			old := "Old"
			rssRow := client.Create(factories.Subscription.For(&user, "user"), func(s *models.Subscription) { s.Rkey, s.Title = "3sub", &old })
			client.Create(factories.Subscription.For(&user, "user").State(func(_ *factory.Faker, s *models.Subscription) {
				s.Rkey, s.Kind, s.Title = "3std", "standardfeed", &old
			}))
			if listing == "remote metadata is stale" {
				stale := rssRecord(feedURLOf(t, client.Context(), rssRow.FeedID))
				stale["title"] = old
				pds.Put(lexicon.Subscription, "3sub", stale)
			}
			repo := newHookedRepo()
			repo.beforeList[lexicon.Subscription] = func(ctx context.Context) {
				if _, err := db.Table("subscriptions").WhereEq("user_id", user.ID).Update(ctx, db.Values{"title": "New local title", "updated_at": date.Now(ctx)}); err != nil {
					t.Error(err)
				}
			}

			syncWith(t, client, user, syncengine.Engine{PDS: repo})

			subs := readerSubscriptions(t, client.Context(), user.ID)
			for _, rkey := range []string{"3sub", "3std"} {
				if row, ok := subs[rkey]; !ok || row.Title == nil || *row.Title != "New local title" {
					t.Errorf("%s = %+v (present %v), want the mirror write made during the listing: the baseline both passes guard against is read before the PDS is listed (law 2)", rkey, row, ok)
				}
			}
		})
	}
}

func TestAStaleSaveListingKeepsASaveMirroredInTheSnapshotSecond(t *testing.T) {
	client := tests.New(t)
	client.FreezeSecond()
	_, user, _ := tests.SignIn(t, client)
	repo := newHookedRepo()
	repo.beforeList[lexicon.Save] = func(ctx context.Context) {
		client.Create(factories.Save.For(&user, "user"), func(s *models.Save) { s.Rkey = "3save" })
	}

	syncWith(t, client, user, syncengine.Engine{PDS: repo})

	if _, ok := readerSaves(t, client.Context(), user.ID)["3save"]; !ok {
		t.Fatal("a save mirrored while the PDS was listed was deleted by the stale listing (law 2)")
	}
}

func TestAStaleRecommendationsListingKeepsAListSavedDuringIt(t *testing.T) {
	for _, save := range []string{"first save", "later save"} {
		t.Run(save, func(t *testing.T) {
			client := tests.New(t)
			client.FreezeSecond()
			_, user, pds := tests.SignIn(t, client)
			if save == "later save" {
				pds.Put(lexicon.Collection, lexicon.OwnCollection, recommendations())
				syncWith(t, client, user, syncengine.Engine{})
			}
			repo := newHookedRepo()
			repo.beforeList[lexicon.Collection] = func(ctx context.Context) {
				now := date.Now(ctx)
				_, err := db.Table("collections").UpsertSet(ctx, []db.Values{{
					"user_id": user.ID, "rkey": lexicon.OwnCollection, "at_uri": "at://did:plc:reader/" + lexicon.Collection + "/" + lexicon.OwnCollection,
					"cid": "bafysavedduringthesync", "items": db.NewJSON([]models.CollectionItem{}), "created_at": now, "updated_at": now,
				}}, []string{"user_id", "rkey"}, db.Values{"cid": db.Excluded("cid"), "updated_at": db.Excluded("updated_at")})
				if err != nil {
					t.Error(err)
				}
			}

			syncWith(t, client, user, syncengine.Engine{PDS: repo})

			mirrored, err := model.Query[models.Collection]().WhereEq("user_id", user.ID).WhereEq("rkey", lexicon.OwnCollection).First(client.Context())
			if err != nil {
				t.Fatalf("the list saved while the PDS was listed is gone: %v (law 2)", err)
			}
			if mirrored.CID != "bafysavedduringthesync" {
				t.Errorf("cid = %s, want the save made during the listing, not the stale listing's (law 2)", mirrored.CID)
			}
		})
	}
}

func TestAReconcileTransactionThatDoesNotCommitFailsTheSync(t *testing.T) {
	client := tests.New(t)
	_, user, pds := tests.SignIn(t, client)
	pds.Put(lexicon.Save, "3save", saveRecord("https://example.com/post"))
	commitFailed := errors.New("commit failed")

	run := syncWith(t, client, user, syncengine.Engine{Transaction: func(ctx context.Context, fn func(context.Context) error) error {
		if err := db.Transaction(ctx, fn); err != nil {
			return err
		}
		return commitFailed
	}})

	if run.Status != models.SyncRunFailed {
		t.Fatalf("status = %s, want failed: done needs a commit proof from every pass (law 2)", run.Status)
	}
}

func TestASyncFailsWhenTheSaveMirrorDoesNotReconcile(t *testing.T) {
	client := tests.New(t)
	_, user, pds := tests.SignIn(t, client)
	pds.Put(lexicon.Save, "3one", saveRecord("https://example.com/post"))
	pds.Put(lexicon.Save, "3two", saveRecord("https://example.com/post"))
	pds.Put(lexicon.Subscription, "3sub", rssRecord("https://feed.example.com/a"))

	run := syncWith(t, client, user, syncengine.Engine{})

	if run.Status != models.SyncRunFailed {
		t.Fatalf("status = %s, want failed after the saves pass could not write", run.Status)
	}
	if saves := readerSaves(t, client.Context(), user.ID); len(saves) != 0 {
		t.Errorf("saves = %+v, want the failed pass rolled back", saves)
	}
	if subs := readerSubscriptions(t, client.Context(), user.ID); len(subs) != 1 {
		t.Errorf("subscriptions = %+v, want the independent subscription pass committed", subs)
	}
}

func TestASyncFailsWhenTheSubscriptionMirrorDoesNotReconcile(t *testing.T) {
	client := tests.New(t)
	_, user, pds := tests.SignIn(t, client)
	pub := client.Create(factories.Feed, func(f *models.Feed) { f.FeedURL, f.Kind = publication, "standardfeed" })
	client.Create(factories.Subscription.For(&user, "user").For(&pub, "feed"), func(s *models.Subscription) { s.Rkey, s.Kind = "3std", "standardfeed" })
	pds.Put(standardfeed.CollectionSubscription, "3std", standardRecord(publication))
	pds.Put(lexicon.Subscription, "3rss", rssRecord(publication))

	if run := syncWith(t, client, user, syncengine.Engine{}); run.Status != models.SyncRunFailed {
		t.Fatalf("status = %s, want failed after the rss pass could not write its row", run.Status)
	}
}

func TestFeedFetchFailuresDoNotFailTheSync(t *testing.T) {
	client := tests.New(t)
	_, user, pds := tests.SignIn(t, client)
	existing := client.Create(factories.Subscription.For(&user, "user"), func(s *models.Subscription) { s.Rkey = "3old" })
	existingURL := feedURLOf(t, client.Context(), existing.FeedID)
	pds.Put(lexicon.Subscription, "3old", rssRecord(existingURL))
	pds.Put(lexicon.Subscription, "3new", rssRecord("https://feed.example.com/new"))
	var mu sync.Mutex
	var fetched []string

	run := syncWith(t, client, user, syncengine.Engine{Fetch: func(_ context.Context, url string) error {
		mu.Lock()
		defer mu.Unlock()
		fetched = append(fetched, url)
		return errors.New("upstream unavailable")
	}})

	if run.Status != models.SyncRunDone {
		t.Fatalf("status = %s, want done when only feed fetches failed (law 2)", run.Status)
	}
	want := []string{existingURL, "https://feed.example.com/new"}
	slices.Sort(fetched)
	slices.Sort(want)
	if !slices.Equal(fetched, want) {
		t.Errorf("fetched = %v, want the followed feed once and the newly followed feed as a top-up", fetched)
	}
}

func TestASidecarCleanupFailureDoesNotFailTheSync(t *testing.T) {
	client := tests.New(t)
	_, user, pds := tests.SignIn(t, client)
	pds.Put(lexicon.Subscription, "3orphan", sidecarRecord(publication, "Orphan"))
	repo := newHookedRepo()
	repo.deleteFailure["3orphan"] = 1

	run := syncWith(t, client, user, syncengine.Engine{PDS: repo})

	if run.Status != models.SyncRunDone || len(repo.deletes) != 1 {
		t.Fatalf("status = %s, deletes = %v, want done after one failed cleanup attempt", run.Status, repo.deletes)
	}
}
