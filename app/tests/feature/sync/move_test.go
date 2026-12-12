package sync_test

import (
	"net/http"
	"slices"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/queuetest"

	"app/jobs"
	"app/lexicon"
	"app/models"
	"app/pds"
	"app/standardfeed"
	"app/syncengine"
	"app/tests"
)

var (
	invalidSave         = map[string]any{"createdAt": "2026-11-01T08:00:00Z"}
	invalidSubscription = map[string]any{"source": map[string]any{"$type": lexicon.Subscription + "#unknownSource"}, "createdAt": "2026-11-01T08:00:00Z"}
)

type moveEnv struct {
	client *laraveltest.Client
	reader *laraveltest.Client
	user   models.User
	pds    *tests.PDS
	queue  *queuetest.Fake
}

func switchable(t *testing.T) moveEnv {
	t.Helper()
	client := tests.New(t)
	queue := queuetest.New(client)
	reader, user, host := tests.SignIn(t, client, func(u *models.User) { u.Storage = new(models.StorageSwitchable) })
	host.SupportSpaces()
	return moveEnv{client: client, reader: reader, user: user, pds: host, queue: queue}
}

func (env moveEnv) request(t *testing.T, method, path string, body any) {
	t.Helper()
	res := tests.InertiaJSON(t, env.reader.WithoutRedirects().From("http://localhost/settings/general"), method, path, body)
	if errs := tests.SessionErrors(res); res.Status >= 400 || len(errs) > 0 {
		t.Fatalf("%s %s = %d %v %s", method, path, res.Status, errs, res.Body)
	}
}

func (env *moveEnv) startMove(t *testing.T) models.SyncRun {
	t.Helper()
	env.request(t, http.MethodPost, "/settings/private-storage", map[string]any{})
	fresh, err := model.Find[models.User](env.client.Context(), env.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	env.user = fresh
	env.reader = env.pds.SignIn(t, env.client, fresh)
	pushed := env.queue.Pushed[pds.MoveToPrivate]()
	if len(pushed) == 0 {
		t.Fatal("starting the switch queued no move")
	}
	return runOf(t, env.client.Context(), pushed[len(pushed)-1].Job.RunID)
}

func (env moveEnv) runMove(t *testing.T, run models.SyncRun) models.SyncRun {
	t.Helper()
	return env.handle(t, pds.MoveToPrivate{RunID: run.ID})
}

func (env moveEnv) resumeMove(t *testing.T, run models.SyncRun) models.SyncRun {
	t.Helper()
	job := pds.MoveToPrivate{RunID: run.ID, Resumed: true}
	env.queue.AssertPushed(func(pushed queuetest.Job[pds.MoveToPrivate]) bool {
		return pushed.Job == job && pushed.Delay == pds.MovePause
	})
	return env.handle(t, job)
}

func (env moveEnv) handle(t *testing.T, job pds.MoveToPrivate) models.SyncRun {
	t.Helper()
	if err := job.Handle(env.client.Context()); err != nil {
		if err := job.Failed(env.client.Context(), err); err != nil {
			t.Fatal(err)
		}
	}
	return runOf(t, env.client.Context(), job.RunID)
}

func (env moveEnv) storage(t *testing.T) string {
	t.Helper()
	fresh, err := model.Find[models.User](env.client.Context(), env.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	return *fresh.Storage
}

func (env moveEnv) mirror(t *testing.T) {
	t.Helper()
	if run := syncWith(t, env.client, env.user, syncengine.Engine{}); run.Status != models.SyncRunDone {
		t.Fatalf("sync status = %s, want done", run.Status)
	}
}

func assertNoPublicReadingRecords(t *testing.T, pds *tests.PDS) {
	t.Helper()
	for _, collection := range []string{lexicon.Subscription, lexicon.Save} {
		if left := pds.Records(collection); len(left) > 0 {
			t.Errorf("public %s = %v, want none left after the switch", collection, left)
		}
	}
}

func TestTheSwitchMovesEveryReadableRecordIntoTheSpaceAndLeavesNothingPublic(t *testing.T) {
	env := switchable(t)
	env.pds.Put(lexicon.Subscription, "3rss", rssRecord("https://feed.example.com/rss"))
	env.pds.Put(standardfeed.CollectionSubscription, "3std", standardRecord(publication))
	env.pds.Put(lexicon.Subscription, "3side", sidecarRecord(publication, "Example Publication"))
	env.pds.Put(lexicon.Save, "3save", saveRecord("https://example.com/saved"))
	env.pds.Put(lexicon.Save, "3bad", invalidSave)
	env.pds.Put(lexicon.Subscription, "3odd", invalidSubscription)

	run := env.startMove(t)
	if run.Status != models.SyncRunPending || env.storage(t) != models.StorageMoving {
		t.Fatalf("run = %s, storage = %s; want a pending move and the reader private from the start", run.Status, env.storage(t))
	}
	run = env.runMove(t, run)

	if run.Status != models.SyncRunDone || run.Moved != 3 || run.Total != 3 {
		t.Errorf("run = %s %d of %d, want done with 3 of 3 moved", run.Status, run.Moved, run.Total)
	}
	if got := env.storage(t); got != models.StoragePrivate {
		t.Errorf("storage = %s, want private", got)
	}
	subs, saves := env.pds.SpaceRecords(lexicon.Subscription), env.pds.SpaceRecords(lexicon.Save)
	if len(subs) != 2 || subs["3rss"] == nil || subs["3side"] == nil || len(saves) != 1 || saves["3save"] == nil {
		t.Errorf("space = %v %v, want 3rss, 3side and 3save under their own keys and nothing invalid", subs, saves)
	}
	assertNoPublicReadingRecords(t, env.pds)
	if len(env.pds.Records(standardfeed.CollectionSubscription)) != 1 {
		t.Error("the public Standardfeed follow was touched; it must stay public")
	}
	env.queue.AssertPushed(func(job queuetest.Job[jobs.SyncReader]) bool { return true })
}

func TestASaveAnEditAndADeleteDuringTheMoveAllStayPrivate(t *testing.T) {
	env := switchable(t)
	env.pds.Put(lexicon.Save, "3edit", saveRecord("https://example.com/edit"))
	env.pds.Put(lexicon.Save, "3gone", saveRecord("https://example.com/gone"))
	env.pds.Put(lexicon.Save, "3kept", saveRecord("https://example.com/kept"))
	env.mirror(t)
	run := env.startMove(t)

	env.request(t, http.MethodPost, "/saves", map[string]any{"itemUrl": "https://example.com/new"})
	env.request(t, http.MethodPatch, "/saves/3edit", map[string]any{"tags": []string{"later"}})
	env.request(t, http.MethodDelete, "/saves/3gone", nil)

	space := env.pds.SpaceRecords(lexicon.Save)
	if len(space) != 2 || space["3edit"] == nil {
		t.Fatalf("space during the move = %v, want the new save and the edit under its own key", space)
	}
	if public := env.pds.Records(lexicon.Save); public["3gone"] != nil || public["3new"] != nil {
		t.Fatalf("public during the move = %v, want the delete gone and no new public save", public)
	}
	env.mirror(t)
	if saves := readerSaves(t, env.client.Context(), env.user.ID); len(saves) != 3 || saves["3gone"].ID != 0 {
		t.Errorf("mirror during the move = %v, want 3edit, 3kept and the new save", saves)
	}

	if run = env.runMove(t, run); run.Status != models.SyncRunDone {
		t.Fatalf("move = %s, want done", run.Status)
	}
	space = env.pds.SpaceRecords(lexicon.Save)
	if len(space) != 3 || space["3gone"] != nil || space["3kept"] == nil {
		t.Errorf("space = %v, want the new save, 3edit and 3kept, and 3gone not back", space)
	}
	if tags, _ := space["3edit"]["tags"].([]any); len(tags) != 1 || tags[0] != "later" {
		t.Errorf("3edit = %v, want the reader's edit, not the public copy", space["3edit"])
	}
	assertNoPublicReadingRecords(t, env.pds)
}

func TestAnEditedThenDeletedRecordDoesNotComeBack(t *testing.T) {
	env := switchable(t)
	env.pds.Put(lexicon.Save, "3edit", saveRecord("https://example.com/edit"))
	env.pds.Put(lexicon.Save, "3kept", saveRecord("https://example.com/kept"))
	env.mirror(t)
	run := env.startMove(t)

	env.request(t, http.MethodPatch, "/saves/3edit", map[string]any{"tags": []string{"later"}})
	env.request(t, http.MethodDelete, "/saves/3edit", nil)

	env.mirror(t)
	if saves := readerSaves(t, env.client.Context(), env.user.ID); saves["3edit"].ID != 0 {
		t.Errorf("a sync brought 3edit back from its public copy: %v", saves)
	}
	if run = env.runMove(t, run); run.Status != models.SyncRunDone {
		t.Fatalf("move = %s, want done", run.Status)
	}
	if space := env.pds.SpaceRecords(lexicon.Save); space["3edit"] != nil {
		t.Errorf("the move copied the deleted 3edit back into the space: %v", space["3edit"])
	}
	assertNoPublicReadingRecords(t, env.pds)
}

func TestAReaderFollowsAndRemovesACustomizedPublicationDuringTheMove(t *testing.T) {
	env := switchable(t)
	env.pds.Put(lexicon.Save, "3save", saveRecord("https://example.com/saved"))
	env.mirror(t)
	run := env.startMove(t)

	before := len(env.pds.Commits())
	env.request(t, http.MethodPost, "/sources", map[string]any{"publication": publication, "title": "Example Publication"})
	if got := methodsOf(env.pds.Commits()[before:]); !slices.Equal(got, []string{"com.atproto.space.applyWrites", "com.atproto.repo.applyWrites"}) {
		t.Fatalf("follow commits = %v, want the metadata in the space first, then the public follow", got)
	}
	if len(env.pds.SpaceRecords(lexicon.Subscription)) != 1 || len(env.pds.Records(standardfeed.CollectionSubscription)) != 1 || len(env.pds.Records(lexicon.Subscription)) != 0 {
		t.Fatalf("space %v, public %v %v; want the metadata private and the follow public", env.pds.SpaceRecords(lexicon.Subscription), env.pds.Records(standardfeed.CollectionSubscription), env.pds.Records(lexicon.Subscription))
	}
	var rkey string
	for key := range readerSubscriptions(t, env.client.Context(), env.user.ID) {
		rkey = key
	}

	before = len(env.pds.Commits())
	env.request(t, http.MethodDelete, "/sources/"+rkey, nil)
	if got := methodsOf(env.pds.Commits()[before:]); !slices.Equal(got, []string{"com.atproto.repo.applyWrites", "com.atproto.space.applyWrites"}) {
		t.Fatalf("removal commits = %v, want the public follow removed first, then the metadata", got)
	}
	if len(env.pds.SpaceRecords(lexicon.Subscription)) != 0 || len(env.pds.Records(standardfeed.CollectionSubscription)) != 0 {
		t.Fatalf("space %v, public %v; want both gone", env.pds.SpaceRecords(lexicon.Subscription), env.pds.Records(standardfeed.CollectionSubscription))
	}
	if subs := readerSubscriptions(t, env.client.Context(), env.user.ID); len(subs) != 0 {
		t.Errorf("subscriptions = %v, want none", subs)
	}

	if run = env.runMove(t, run); run.Status != models.SyncRunDone {
		t.Fatalf("move = %s, want done", run.Status)
	}
	if subs := env.pds.SpaceRecords(lexicon.Subscription); len(subs) != 0 {
		t.Errorf("space subscriptions = %v, want the removed metadata not back", subs)
	}
	assertNoPublicReadingRecords(t, env.pds)
}

func TestOneCommitDuringTheMoveCanDropAPublicDuplicateBesideARecordInTheSpace(t *testing.T) {
	env := switchable(t)
	env.pds.Put(lexicon.Subscription, "3sub", rssRecord(httpFeedURL))
	env.pds.Put(lexicon.Subscription, "3twin", rssRecord(httpsFeedURL))
	save := saveRecord("https://blog.example.com/post")
	save["feedUrl"] = httpFeedURL
	env.pds.Put(lexicon.Save, "3save", save)
	env.mirror(t)
	if _, err := db.Table("feeds").WhereEq("feed_url", httpFeedURL).Update(env.client.Context(), db.Values{"serves_https": true}); err != nil {
		t.Fatal(err)
	}
	run := env.startMove(t)
	env.request(t, http.MethodPatch, "/saves/3save", map[string]any{"tags": []string{"later"}})

	before := len(env.pds.Commits())
	env.mirror(t)

	if got := methodsOf(env.pds.Commits()[before:]); !slices.Equal(got, []string{"com.atproto.space.applyWrites"}) {
		t.Fatalf("commits = %v, want one space applyWrites that leaves the public duplicate to the move", got)
	}
	if feedURL, _ := env.pds.SpaceRecords(lexicon.Save)["3save"]["feedUrl"].(string); feedURL != httpsFeedURL {
		t.Errorf("space save = %v, want it moved to the https feed", env.pds.SpaceRecords(lexicon.Save)["3save"])
	}
	if subs := readerSubscriptions(t, env.client.Context(), env.user.ID); len(subs) != 1 || subs["3twin"].ID == 0 {
		t.Errorf("subscriptions = %v, want only the https twin", subs)
	}

	if run = env.runMove(t, run); run.Status != models.SyncRunDone {
		t.Fatalf("move = %s, want done", run.Status)
	}
	assertNoPublicReadingRecords(t, env.pds)
	if subs := env.pds.SpaceRecords(lexicon.Subscription); len(subs) != 1 || subs["3twin"] == nil {
		t.Errorf("space subscriptions = %v, want only the https twin", subs)
	}
}

func TestARefusedCommitDuringTheMoveKeepsThePublicDuplicateListed(t *testing.T) {
	env := switchable(t)
	env.pds.Put(lexicon.Subscription, "3sub", rssRecord(httpFeedURL))
	env.pds.Put(lexicon.Subscription, "3twin", rssRecord(httpsFeedURL))
	save := saveRecord("https://blog.example.com/post")
	save["feedUrl"] = httpFeedURL
	env.pds.Put(lexicon.Save, "3save", save)
	env.mirror(t)
	if _, err := db.Table("feeds").WhereEq("feed_url", httpFeedURL).Update(env.client.Context(), db.Values{"serves_https": true}); err != nil {
		t.Fatal(err)
	}
	env.startMove(t)
	env.request(t, http.MethodPatch, "/saves/3save", map[string]any{"tags": []string{"later"}})

	env.pds.RefuseCommitsAfter(0, http.StatusInternalServerError)
	syncWith(t, env.client, env.user, syncengine.Engine{})
	syncWith(t, env.client, env.user, syncengine.Engine{})

	if subs := readerSubscriptions(t, env.client.Context(), env.user.ID); subs["3sub"].ID == 0 {
		t.Errorf("subscriptions = %v, want the public duplicate still listed after the refused commit", subs)
	}
}

func TestAMoveThatFailsPartwayRerunsAndRemovesWhatTheReaderDeletedMeanwhile(t *testing.T) {
	env := switchable(t)
	env.pds.Put(lexicon.Save, "3copied", saveRecord("https://example.com/copied"))
	env.pds.Put(lexicon.Save, "3kept", saveRecord("https://example.com/kept"))
	env.pds.Put(lexicon.Subscription, "3rss", rssRecord("https://feed.example.com/rss"))
	env.pds.Put(lexicon.Save, "3bad", invalidSave)
	env.mirror(t)
	run := env.startMove(t)

	env.pds.RefuseCommitsAfter(2, http.StatusInternalServerError)
	if run = env.runMove(t, run); run.Status != models.SyncRunRunning {
		t.Fatalf("run = %s, want it paused after copying part of the move", run.Status)
	}
	if run = env.resumeMove(t, run); run.Status != models.SyncRunFailed || env.storage(t) != models.StorageMoving {
		t.Fatalf("run = %s, storage = %s; want a failed move once the resumed move could not finish a step, leaving the reader private", run.Status, env.storage(t))
	}
	if env.pds.SpaceRecords(lexicon.Save)["3copied"] == nil || env.pds.Records(lexicon.Save)["3copied"] == nil {
		t.Fatal("want 3copied copied into the space with its public copy still there before the reader deletes it")
	}
	env.pds.RefuseCommitsAfter(0, 0)

	env.request(t, http.MethodDelete, "/saves/3copied", nil)
	if env.pds.SpaceRecords(lexicon.Save)["3copied"] != nil {
		t.Fatal("the delete left 3copied in the space")
	}
	env.mirror(t)
	if saves := readerSaves(t, env.client.Context(), env.user.ID); saves["3copied"].ID != 0 {
		t.Errorf("a sync brought 3copied back from its public copy: %v", saves)
	}

	rerun := env.startMove(t)
	if rerun.ID != run.ID || rerun.Status != models.SyncRunPending {
		t.Fatalf("try again = %s %s, want the failed run %s pending again", rerun.ID, rerun.Status, run.ID)
	}
	if run = env.runMove(t, rerun); run.Status != models.SyncRunDone {
		t.Fatalf("rerun = %s, want done", run.Status)
	}
	assertNoPublicReadingRecords(t, env.pds)
	space := env.pds.SpaceRecords(lexicon.Save)
	if len(space) != 1 || space["3kept"] == nil {
		t.Errorf("space saves = %v, want only 3kept: no deleted record back and nothing invalid", space)
	}
	if subs := env.pds.SpaceRecords(lexicon.Subscription); subs["3rss"] == nil {
		t.Errorf("space subscriptions = %v, want 3rss", subs)
	}
}

func TestAMoveThatFailsBeforeCountingReportsWhatTheIndexStillHasPublic(t *testing.T) {
	env := switchable(t)
	env.pds.Put(lexicon.Subscription, "3one", rssRecord("https://one.example.com/rss"))
	env.pds.Put(lexicon.Subscription, "3two", rssRecord("https://two.example.com/rss"))
	env.pds.Put(lexicon.Subscription, "3three", rssRecord("https://three.example.com/rss"))
	env.pds.Put(standardfeed.CollectionSubscription, "3std", standardRecord(publication))
	env.pds.Put(lexicon.Save, "3save", saveRecord("https://example.com/saved"))
	env.mirror(t)
	run := env.startMove(t)
	env.request(t, http.MethodPost, "/saves", map[string]any{"itemUrl": "https://example.com/new"})

	if _, err := db.Table("oauth_sessions").WhereEq("user_id", env.user.ID).Delete(env.client.Context()); err != nil {
		t.Fatal(err)
	}
	if run = env.runMove(t, run); run.Status != models.SyncRunFailed || run.Total != 0 {
		t.Fatalf("run = %s %d of %d, want a failed move that never counted", run.Status, run.Moved, run.Total)
	}

	move := env.pds.SignIn(t, env.client, env.user).Get("/settings/general").AssertDeferred("privateStorage").LoadDeferredProps().Prop[map[string]any]("privateStorage")["move"].(map[string]any)
	if move["status"] != models.SyncRunFailed || move["moved"] != float64(0) || move["total"] != float64(4) {
		t.Errorf("move = %v, want failed at 0 of 4: three sources and a save still public, the Standardfeed follow and the new private save not counted", move)
	}
}

func TestAMoveThatTheHostRefusesPausesAndResumes(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusBadRequest, http.StatusBadGateway} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			env := switchable(t)
			env.pds.Put(lexicon.Save, "3save", saveRecord("https://example.com/saved"))
			env.pds.Put(lexicon.Subscription, "3rss", rssRecord("https://feed.example.com/rss"))
			run := env.startMove(t)

			env.pds.RefuseCommitsAfter(0, status)
			if run = env.runMove(t, run); run.Status != models.SyncRunRunning {
				t.Fatalf("run = %s, want it still running while paused", run.Status)
			}
			env.pds.RefuseCommitsAfter(0, 0)

			if run = env.resumeMove(t, run); run.Status != models.SyncRunDone {
				t.Fatalf("resumed move = %s, want done", run.Status)
			}
			assertNoPublicReadingRecords(t, env.pds)
		})
	}
}

func TestAMoveFailsWhenAPauseDidNotHelp(t *testing.T) {
	env := switchable(t)
	env.pds.Put(lexicon.Save, "3save", saveRecord("https://example.com/saved"))
	run := env.startMove(t)

	env.pds.RefuseCommitsAfter(0, http.StatusBadRequest)
	if run = env.runMove(t, run); run.Status != models.SyncRunRunning {
		t.Fatalf("run = %s, want it paused", run.Status)
	}
	if run = env.resumeMove(t, run); run.Status != models.SyncRunFailed {
		t.Fatalf("resumed move = %s, want failed so the reader can try again", run.Status)
	}
	if env.storage(t) != models.StorageMoving {
		t.Errorf("storage = %s, want the reader still moving", env.storage(t))
	}
}

func TestOnlyASwitchableReaderCanStartTheSwitch(t *testing.T) {
	for storage, prepare := range map[string]func(*tests.PDS){
		models.StoragePrivate: (*tests.PDS).SupportSpaces,
		models.StoragePublic:  func(*tests.PDS) {},
	} {
		t.Run(storage, func(t *testing.T) {
			client := tests.New(t)
			queue := queuetest.New(client)
			reader, user, host := tests.SignIn(t, client, func(u *models.User) { u.Storage = new(storage) })
			prepare(host)
			host.Put(lexicon.Save, "3save", saveRecord("https://example.com/saved"))

			res := tests.InertiaJSON(t, reader.WithoutRedirects().From("http://localhost/settings/general"), http.MethodPost, "/settings/private-storage", map[string]any{})
			if len(tests.SessionErrors(res)["not_found"]) == 0 {
				t.Errorf("response = %d %s, want not_found", res.Status, res.Body)
			}
			queue.AssertNotPushed[pds.MoveToPrivate]()
			if fresh, _ := model.Find[models.User](client.Context(), user.ID); *fresh.Storage != storage {
				t.Errorf("storage = %s, want %s unchanged", *fresh.Storage, storage)
			}
		})
	}
}
