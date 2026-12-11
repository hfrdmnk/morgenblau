package sync_test

import (
	"testing"

	"go.laravel.com/model"

	"app/lexicon"
	"app/models"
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
