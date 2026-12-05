package sync_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/inertia"
	"go.laravel.com/laraveltest"
	"go.laravel.com/queue"
	"go.laravel.com/queuetest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/actions"
	"app/database/factories"
	"app/events"
	"app/jobs"
	"app/lexicon"
	"app/models"
	"app/syncengine"
	"app/tests"
)

func finishedRun(t *testing.T, client *laraveltest.Client, userID int64, status string, finished time.Time) models.SyncRun {
	t.Helper()
	return client.Create(factories.SyncRun, func(r *models.SyncRun) {
		r.UserID, r.Status, r.StartedAt, r.FinishedAt = &userID, status, finished.Add(-time.Minute), &finished
	})
}

func TestASecondSyncWhileOneIsPendingReusesIt(t *testing.T) {
	client := tests.New(t)
	queue := queuetest.New(client)
	_, user, _ := tests.SignIn(t, client)

	ids := make([]string, 20)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Go(func() {
			run, err := actions.StartReaderSync(db.Concurrent(client.Context()), user.ID, events.SyncLogin)
			if err != nil {
				t.Error(err)
			}
			ids[i] = run.ID
		})
	}
	wg.Wait()

	for _, id := range ids {
		if id != ids[0] {
			t.Fatalf("run ids diverged: %v", ids)
		}
	}
	client.AssertDatabaseCount("sync_runs", 1)
	queue.AssertPushedTimes[jobs.SyncReader](1)
}

func TestAManualRefreshDuringARunningSyncWaitsForALaterPass(t *testing.T) {
	for name, tc := range map[string]struct {
		trigger events.SyncTrigger
		passes  int
	}{
		"manual refresh": {events.SyncManual, 2},
		"repair":         {events.SyncRepair, 2},
		"entry":          {events.SyncLogin, 1},
	} {
		t.Run(name, func(t *testing.T) {
			client := tests.New(t)
			queue := queuetest.New(client)
			_, user, _ := tests.SignIn(t, client)
			run, err := actions.StartReaderSync(client.Context(), user.ID, events.SyncLogin)
			if err != nil {
				t.Fatal(err)
			}
			repo := newHookedRepo()
			repo.beforeList[lexicon.Save] = func(context.Context) {
				if repo.calls(lexicon.Save) > 1 {
					return
				}
				again, err := actions.StartReaderSync(client.Context(), user.ID, tc.trigger)
				if err != nil || again.ID != run.ID {
					t.Errorf("refresh during the run = %s, %v; want the running run %s reused", again.ID, err, run.ID)
				}
			}

			if err := (syncengine.Engine{PDS: repo, Fetch: noFetch}).SyncReader(client.Context(), run.ID); err != nil {
				t.Fatal(err)
			}

			if got := repo.calls(lexicon.Save); got != tc.passes {
				t.Errorf("passes = %d, want %d: a refresh asked for mid-pass answers with a later pass, an entry sync reuses the running one", got, tc.passes)
			}
			if got := runOf(t, client.Context(), run.ID); got.Status != models.SyncRunDone {
				t.Errorf("status = %s, want done", got.Status)
			}
			queue.AssertPushedTimes[jobs.SyncReader](1)
		})
	}
}

func TestASyncStuckPastTheStaleWindowIsFailedAndReplaced(t *testing.T) {
	client := tests.New(t).FreezeSecond()
	queue := queuetest.New(client)
	_, user, _ := tests.SignIn(t, client)
	stuck, err := actions.StartReaderSync(client.Context(), user.ID, events.SyncLogin)
	if err != nil {
		t.Fatal(err)
	}

	client.Travel(11 * time.Minute)
	fresh, err := actions.StartReaderSync(client.Context(), user.ID, events.SyncLogin)
	if err != nil {
		t.Fatal(err)
	}

	if fresh.ID == stuck.ID {
		t.Fatal("a run no worker touched for longer than the stale window was reused")
	}
	if got := runOf(t, client.Context(), stuck.ID).Status; got != models.SyncRunFailed {
		t.Errorf("stuck run = %s, want failed", got)
	}
	queue.AssertPushedTimes[jobs.SyncReader](2)
}

func withProbePage() laraveltest.Option {
	return laraveltest.OptionFunc(func(t testing.TB, options *laravel.Options) {
		routes := options.Routes.Web
		options.Routes.Web = func(route *routing.Router, cfg *config.Config) {
			route.Get("/__probe/page", func(r *web.Request) *web.Response {
				return inertia.Render("Error", inertia.Props{"status": 200})
			})
			routes(route, cfg)
		}
	})
}

func TestRefreshingTheDigestStartsAManualSyncAndFlashesBack(t *testing.T) {
	client := tests.New(t, withProbePage())
	queue := queuetest.New(client)
	reader, user, _ := tests.SignIn(t, client)

	reader.WithoutRedirects().WithHeader("Referer", "/__probe/page").Post("/digest/refresh", nil).AssertRedirect("/__probe/page")

	client.AssertDatabaseHas("sync_runs", db.Values{"user_id": user.ID, "kind": models.SyncRunSyncUser, "trigger": "manual", "status": models.SyncRunPending})
	queue.AssertPushed[jobs.SyncReader]()
	reader.WithHeader("Referer", "/__probe/page").Post("/digest/refresh", nil).AssertFlash("toast", "Refreshing your sources")
	client.AssertDatabaseCount("sync_runs", 1)
}

func TestAGuestCannotRefreshTheDigest(t *testing.T) {
	client := tests.New(t)
	queue := queuetest.New(client)

	client.WithoutRedirects().Post("/digest/refresh", nil).AssertRedirect("/login")

	client.AssertDatabaseCount("sync_runs", 0)
	queue.AssertNothingPushed()
}

func TestTheSyncReaderJobRunsTheSync(t *testing.T) {
	client := tests.New(t)
	_, user, pds := tests.SignIn(t, client)
	pds.Put(lexicon.Save, "3save", saveRecord("https://example.com/post"))
	run := client.Create(factories.SyncRun, func(r *models.SyncRun) { r.UserID, r.Status = &user.ID, models.SyncRunPending })

	client.Attempt(jobs.SyncReader{RunID: run.ID}).AssertSucceeded()

	if got := runOf(t, client.Context(), run.ID).Status; got != models.SyncRunDone {
		t.Errorf("status = %s, want done", got)
	}
	client.AssertDatabaseHas("saves", db.Values{"user_id": user.ID, "rkey": "3save"})
}

func TestAJobThatGivesUpFailsItsRun(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	syncRun := client.Create(factories.SyncRun, func(r *models.SyncRun) { r.UserID, r.Status = &user.ID, models.SyncRunRunning })
	fetchRun := client.Create(factories.SyncRun, func(r *models.SyncRun) {
		r.UserID, r.Kind, r.Status = &user.ID, models.SyncRunFetchFeed, models.SyncRunPending
	})

	if err := (jobs.SyncReader{RunID: syncRun.ID}).Failed(client.Context(), context.DeadlineExceeded); err != nil {
		t.Fatal(err)
	}
	if err := (jobs.FetchFeed{RunID: fetchRun.ID}).Failed(client.Context(), context.DeadlineExceeded); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{syncRun.ID, fetchRun.ID} {
		if got := runOf(t, client.Context(), id); got.Status != models.SyncRunFailed || got.FinishedAt == nil {
			t.Errorf("run %s = %s, want failed with a finish time so the UI stops waiting", id, got.Status)
		}
	}
}

func TestAFeedThatNeedsAFetchIsFetchedForItsRun(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		want   string
	}{
		"the fetch succeeds": {http.StatusOK, models.SyncRunDone},
		"the fetch fails":    {http.StatusInternalServerError, models.SyncRunFailed},
	} {
		t.Run(name, func(t *testing.T) {
			client := tests.New(t)
			user := client.Create(factories.User)
			feed := newFeedServer(t, "")
			feed.serve(tc.status, rssLinked(feed.URL+"/", `<item><title>Post</title><link>https://site.example.com/post</link><guid>post</guid></item>`))
			allowFeeds(client, feed)
			stored := catalogFeed(client, feed.URL+"/feed.xml")
			run := client.Create(factories.SyncRun, func(r *models.SyncRun) {
				r.UserID, r.FeedID, r.Kind, r.Status = &user.ID, &stored.ID, models.SyncRunFetchFeed, models.SyncRunPending
			})

			if err := event.Dispatch(client.Context(), events.FeedNeedsFetch{UserID: user.ID, FeedID: stored.ID, RunID: run.ID}); err != nil {
				t.Fatal(err)
			}

			if got := runOf(t, client.Context(), run.ID); got.Status != tc.want || got.FinishedAt == nil {
				t.Errorf("run = %s, want %s with a finish time", got.Status, tc.want)
			}
			if feed.requests() != 1 {
				t.Errorf("requests = %d, want 1", feed.requests())
			}
		})
	}
}

func TestTheFeedNeedsFetchListenerQueuesTheFetchForItsRun(t *testing.T) {
	client := tests.New(t)
	queue := queuetest.New(client)

	if err := event.Dispatch(client.Context(), events.FeedNeedsFetch{UserID: 1, FeedID: 2, RunID: "01JEXAMPLERUN"}); err != nil {
		t.Fatal(err)
	}

	queue.AssertPushed(func(job queuetest.Job[jobs.FetchFeed]) bool { return job.Job.RunID == "01JEXAMPLERUN" })
}

func TestAFetchFeedJobQueuedBeforeTheListenerWasQueuedStillRuns(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	user := client.Create(factories.User)
	feed := newFeedServer(t, "")
	feed.serve(http.StatusOK, rssLinked(feed.URL+"/", `<item><title>Post</title><link>https://site.example.com/post</link><guid>post</guid></item>`))
	allowFeeds(client, feed)
	stored := catalogFeed(client, feed.URL+"/feed.xml")
	run := client.Create(factories.SyncRun, func(r *models.SyncRun) {
		r.UserID, r.FeedID, r.Kind, r.Status = &user.ID, &stored.ID, models.SyncRunFetchFeed, models.SyncRunPending
	})

	if _, err := queue.Dispatch(client.Context(), jobs.FetchFeed{RunID: run.ID}); err != nil {
		t.Fatal(err)
	}
	payload, err := db.Table("jobs").Value[string](client.Context(), "payload")
	if err != nil || !strings.Contains(payload, `"job":"app/jobs.FetchFeed"`) {
		t.Fatalf("payload = %s, %v, want the job stored under the name existing queued fetches carry", payload, err)
	}
	client.Command("queue:work --stop-when-empty").AssertSuccessful()

	if got := runOf(t, client.Context(), run.ID); got.Status != models.SyncRunDone {
		t.Errorf("run = %s, want done", got.Status)
	}
}

func TestActiveRunAndRunForAreScopedToTheReader(t *testing.T) {
	client := tests.New(t).FreezeSecond()
	alice, bob := client.Create(factories.User), client.Create(factories.User)
	ctx := client.Context()
	if active, err := actions.ActiveRun(ctx, alice.ID); err != nil || active != nil {
		t.Fatalf("active run with none = %v, %v; want nil", active, err)
	}
	run := client.Create(factories.SyncRun, func(r *models.SyncRun) { r.UserID, r.Status = &alice.ID, models.SyncRunRunning })

	if active, err := actions.ActiveRun(ctx, alice.ID); err != nil || active == nil || active.ID != run.ID {
		t.Errorf("alice's active run = %v, %v; want %s", active, err, run.ID)
	}
	if active, err := actions.ActiveRun(ctx, bob.ID); err != nil || active != nil {
		t.Errorf("bob's active run = %v, %v; want nil", active, err)
	}
	if got, err := actions.RunFor(ctx, alice.ID, run.ID); err != nil || got.ID != run.ID {
		t.Errorf("RunFor(alice) = %v, %v", got.ID, err)
	}
	if _, err := actions.RunFor(ctx, bob.ID, run.ID); !db.IsNotFound(err) {
		t.Errorf("RunFor(bob) err = %v, want not found: a run belongs to the reader who started it", err)
	}
}

func TestAFinishedRunStaysReadableForTheRetentionWindow(t *testing.T) {
	client := tests.New(t).FreezeSecond()
	user := client.Create(factories.User)
	run := finishedRun(t, client, user.ID, models.SyncRunDone, client.Now())

	client.Travel(actions.SyncRunRetention - time.Second)
	if _, err := actions.RunFor(client.Context(), user.ID, run.ID); err != nil {
		t.Errorf("run within retention: %v", err)
	}
	if latest, err := actions.LatestSync(client.Context(), user.ID); err != nil || latest == nil || latest.ID != run.ID {
		t.Errorf("latest sync within retention = %v, %v", latest, err)
	}

	client.Travel(2 * time.Second)
	if _, err := actions.RunFor(client.Context(), user.ID, run.ID); !db.IsNotFound(err) {
		t.Errorf("run past retention err = %v, want not found", err)
	}
	if latest, err := actions.LatestSync(client.Context(), user.ID); err != nil || latest != nil {
		t.Errorf("latest sync past retention = %v, %v; want nil", latest, err)
	}
}

func TestPruningKeepsTheLatestFailureUntilALaterSyncFinishes(t *testing.T) {
	client := tests.New(t).FreezeSecond()
	user := client.Create(factories.User)
	failed := finishedRun(t, client, user.ID, models.SyncRunFailed, client.Now())
	done := finishedRun(t, client, user.ID, models.SyncRunDone, client.Now().Add(-time.Hour))
	done.StartedAt = client.Now().Add(-2 * time.Hour)
	if _, err := db.Table("sync_runs").WhereEq("id", done.ID).Update(client.Context(), db.Values{"started_at": done.StartedAt}); err != nil {
		t.Fatal(err)
	}

	client.Travel(time.Hour)
	if err := actions.PruneSyncRuns(client.Context()); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("sync_runs", db.Values{"id": failed.ID})
	client.AssertDatabaseMissing("sync_runs", db.Values{"id": done.ID})
	if latest, err := actions.LatestSync(client.Context(), user.ID); err != nil || latest == nil || latest.ID != failed.ID {
		t.Fatalf("latest sync after pruning = %v, %v; want the unresolved failure %s", latest, err, failed.ID)
	}

	retry := client.Create(factories.SyncRun, func(r *models.SyncRun) { r.UserID, r.Status = &user.ID, models.SyncRunRunning })
	if latest, _ := actions.LatestSync(client.Context(), user.ID); latest == nil || latest.ID != retry.ID {
		t.Fatalf("latest sync during the retry = %v, want the active retry", latest)
	}
	if _, err := db.Table("sync_runs").WhereEq("id", retry.ID).Update(client.Context(), db.Values{"status": models.SyncRunDone, "finished_at": client.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := actions.PruneSyncRuns(client.Context()); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseMissing("sync_runs", db.Values{"id": failed.ID})
	client.AssertDatabaseHas("sync_runs", db.Values{"id": retry.ID})
}

func TestPruningFailsRunsNoWorkerFinished(t *testing.T) {
	client := tests.New(t).FreezeSecond()
	user := client.Create(factories.User)
	stuck := client.Create(factories.SyncRun, func(r *models.SyncRun) { r.UserID, r.Status = &user.ID, models.SyncRunRunning })

	client.Travel(11 * time.Minute)
	if err := actions.PruneSyncRuns(client.Context()); err != nil {
		t.Fatal(err)
	}

	if got := runOf(t, client.Context(), stuck.ID); got.Status != models.SyncRunFailed || got.FinishedAt == nil {
		t.Errorf("stuck run = %s, want failed", got.Status)
	}
}

func TestASlowFeedFinishesAfterTheSyncWhileTheDigestKeepsWaitingForIt(t *testing.T) {
	client := tests.New(t)
	reader, user, pds := tests.SignIn(t, client)
	pds.Put(lexicon.Subscription, "3fast", rssRecord("https://fast.example.com/feed.xml"))
	pds.Put(lexicon.Subscription, "3slow", rssRecord("https://slow.example.com/feed.xml"))
	release := make(chan struct{})
	engine := syncengine.Engine{FetchWindow: 50 * time.Millisecond, Fetch: func(ctx context.Context, url string) error {
		if url == "https://slow.example.com/feed.xml" {
			<-release
		}
		return nil
	}}
	hasActiveJob := func() any {
		return reader.Get("/").AssertDeferred("digest").LoadDeferredProps().Prop[map[string]any]("digest")["hasActiveJob"]
	}

	run := pendingRun(t, client, user.ID)
	synced := make(chan error, 1)
	go func() { synced <- engine.SyncReader(client.Context(), run) }()
	ctx := client.Context()
	for deadline := time.Now().Add(5 * time.Second); runOf(t, ctx, run).Status != models.SyncRunDone; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			close(release)
			t.Fatalf("sync status = %s, want done while the slow feed is still fetching", runOf(t, ctx, run).Status)
		}
	}

	slow := readerSubscriptions(t, ctx, user.ID)["3slow"]
	client.AssertDatabaseHas("sync_runs", db.Values{"user_id": user.ID, "feed_id": slow.FeedID, "kind": models.SyncRunFetchFeed, "status": models.SyncRunRunning})
	client.AssertDatabaseCount("sync_runs", 2)
	if got := hasActiveJob(); got != true {
		t.Errorf("hasActiveJob = %v after the sync, want true while the slow feed fetches", got)
	}

	close(release)
	if err := <-synced; err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("sync_runs", db.Values{"feed_id": slow.FeedID, "kind": models.SyncRunFetchFeed, "status": models.SyncRunDone})
	if got := hasActiveJob(); got != false {
		t.Errorf("hasActiveJob = %v once the slow feed landed, want false", got)
	}
}

func TestTheSyncSkipsFeedsFetchedInTheLastFewMinutes(t *testing.T) {
	client := tests.New(t).TravelTo(pipelineNow)
	_, user, pds := tests.SignIn(t, client)
	for rkey, ago := range map[string]time.Duration{"3fresh": 4 * time.Minute, "3stale": 6 * time.Minute} {
		feedURL := "https://" + rkey[1:] + ".example.com/feed.xml"
		fetchedAt := pipelineNow.Add(-ago)
		catalogFeed(client, feedURL, func(f *models.Feed) { f.LastFetchedAt = &fetchedAt })
		pds.Put(lexicon.Subscription, rkey, rssRecord(feedURL))
	}
	syncWith(t, client, user, syncengine.Engine{})
	var mu sync.Mutex
	var fetched []string

	syncWith(t, client, user, syncengine.Engine{Fetch: func(_ context.Context, url string) error {
		mu.Lock()
		defer mu.Unlock()
		fetched = append(fetched, url)
		return nil
	}})

	if len(fetched) != 1 || fetched[0] != "https://stale.example.com/feed.xml" {
		t.Errorf("fetched = %v, want only the feed last fetched over five minutes ago", fetched)
	}
}
