package syncengine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/task"

	"app/atsession"
	"app/models"
	"app/pds"
	"app/services"
)

const (
	passTimeout = 5 * time.Minute
	fetchWindow = 3 * time.Second
	freshFor    = 5 * time.Minute
)

type Engine struct {
	PDS         Repo
	Fetch       func(ctx context.Context, feedURL string) error
	Transaction func(ctx context.Context, fn func(ctx context.Context) error) error
	FetchWindow time.Duration
}

type syncReceipt struct {
	rss          *committed[models.Subscription]
	standardfeed *committed[models.Subscription]
	saves        *committed[models.Save]
}

func (e Engine) SyncReader(ctx context.Context, runID string) error {
	run, err := model.Find[models.SyncRun](ctx, runID)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load sync run: %w", err)
	}
	if run.Kind != models.SyncRunSyncUser || run.UserID == nil || isFinished(run.Status) {
		return nil
	}
	user, err := model.Find[models.User](ctx, *run.UserID)
	if err != nil {
		return fmt.Errorf("load reader %d: %w", *run.UserID, err)
	}
	for {
		started, err := db.Table("sync_runs").WhereEq("id", runID).WhereIn("status", activeStatuses).Update(ctx, db.Values{
			"status":     models.SyncRunRunning,
			"rerun":      false,
			"updated_at": date.Now(ctx),
		})
		if err != nil {
			return fmt.Errorf("start sync pass: %w", err)
		}
		if started == 0 {
			return nil
		}
		began := time.Now()
		passCtx, cancel := context.WithTimeout(ctx, passTimeout)
		fetches := e.startFetches(passCtx, user.ID)
		receipt, err := e.pass(passCtx, user, fetches)
		if err != nil {
			slog.WarnContext(ctx, "sync_user: failed", "user", user.ID, "err", err)
		}
		reconciled := time.Since(began)
		late := fetches.settle(e.fetchWindow())
		finished, err := e.finishSync(ctx, runID, receipt, err)
		slog.InfoContext(ctx, "sync_user: pass finished", "user", user.ID, "reconciled", reconciled, "finished", time.Since(began), "late_fetches", late)
		fetches.wait()
		cancel()
		if err != nil {
			return fmt.Errorf("close sync run: %w", err)
		}
		if finished {
			return nil
		}
	}
}

func (e Engine) finishSync(ctx context.Context, runID string, r syncReceipt, err error) (bool, error) {
	if err != nil || r.rss == nil || r.standardfeed == nil || r.saves == nil {
		return closeSyncRun(ctx, runID, db.Values{"status": models.SyncRunFailed})
	}
	return closeSyncRun(ctx, runID, db.Values{"status": models.SyncRunDone})
}

func closeSyncRun(ctx context.Context, runID string, values db.Values) (bool, error) {
	now := date.Now(ctx)
	values["finished_at"] = now
	values["updated_at"] = now
	closed, err := db.Table("sync_runs").WhereEq("id", runID).WhereIn("status", activeStatuses).WhereEq("rerun", false).Update(ctx, values)
	return closed > 0, err
}

func isFinished(status string) bool {
	return status == models.SyncRunDone || status == models.SyncRunFailed
}

func (e Engine) pass(ctx context.Context, user models.User, fetches *feedFetches) (syncReceipt, error) {
	due, err := feedsDue(ctx, user.ID)
	if err != nil {
		return syncReceipt{}, err
	}
	fetches.add(due...)
	sess, err := resumeReaderSession(ctx, user)
	if err != nil {
		return syncReceipt{}, fmt.Errorf("resume session: %w", err)
	}
	return e.reconcileAndFetch(ctx, user, sess, fetches)
}

func feedsDue(ctx context.Context, userID int64) ([]string, error) {
	now := date.Now(ctx)
	return db.Table("feeds").
		WhereIn("id", db.Table("subscriptions").Select("feed_id").WhereEq("user_id", userID)).
		WhereGroup(func(q *db.Query) *db.Query {
			return q.WhereNull("last_fetched_at").OrWhereLt("last_fetched_at", now.Add(-freshFor))
		}).
		WhereNotIn("id", db.Table("sync_runs").Select("feed_id").
			WhereEq("kind", models.SyncRunFetchFeed).
			WhereIn("status", activeStatuses).
			WhereNotNull("feed_id").
			WhereGe("updated_at", now.Add(-passTimeout))).
		Pluck[string](ctx, "feed_url")
}

func resumeReaderSession(ctx context.Context, user models.User) (*atsession.Session, error) {
	did, err := syntax.ParseDID(user.DID)
	if err != nil {
		return nil, err
	}
	sessionID, err := db.Table("oauth_sessions").
		WhereEq("user_id", user.ID).
		OrderByDesc("updated_at").
		OrderByDesc("id").
		Value[string](ctx, "session_id")
	if err != nil {
		return nil, err
	}
	svc := services.From(ctx)
	unlock, err := svc.SessionStore.LockSession(ctx, did, sessionID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	sess, err := svc.Sessions.ResumeSession(ctx, did, sessionID)
	if err != nil {
		return nil, err
	}
	if err := sess.RefreshTokens(ctx); err != nil {
		slog.WarnContext(ctx, "sync_user: eager token refresh failed", "user", user.ID, "err", err)
	}
	return sess, nil
}

func (e Engine) reconcileAndFetch(ctx context.Context, user models.User, sess *atsession.Session, fetches *feedFetches) (syncReceipt, error) {
	if e.PDS == nil {
		recheckStorage(ctx, &user, sess)
		e.PDS = pds.ReaderRepo{Reader: &user}
	}
	moved, err := e.upgradeToHTTPS(ctx, user, sess)
	if err != nil {
		slog.WarnContext(ctx, "sync_user: https upgrade failed, the next sync retries", "user", user.ID, "err", err)
	}
	fetches.add(moved...)

	snapshotAt := date.Now(ctx)
	snapshot, err := readerSubscriptions(ctx, user.ID)
	if err != nil {
		return syncReceipt{}, err
	}
	var (
		receipt  syncReceipt
		added    []string
		subsErr  error
		savesErr error
	)
	err = task.Run(ctx,
		func(ctx context.Context) error {
			receipt.rss, receipt.standardfeed, subsErr = e.reconcileSubscriptions(ctx, user, sess, snapshot, snapshotAt, func(url string) { added = append(added, url) })
			return nil
		},
		func(ctx context.Context) error {
			receipt.saves, savesErr = e.reconcileSaves(ctx, user, sess)
			return nil
		},
	)
	if err != nil {
		return receipt, err
	}
	fetches.add(added...)

	var reconcileErrs []error
	if subsErr != nil {
		reconcileErrs = append(reconcileErrs, fmt.Errorf("subscriptions reconcile: %w", subsErr))
	}
	if savesErr != nil {
		reconcileErrs = append(reconcileErrs, fmt.Errorf("saves reconcile: %w", savesErr))
	}
	return receipt, errors.Join(reconcileErrs...)
}

func recheckStorage(ctx context.Context, user *models.User, sess *atsession.Session) {
	if storage := pds.StorageOf(user); storage != "" && storage != models.StoragePublic {
		return
	}
	if _, err := pds.DecideStorage(ctx, user, sess); err != nil {
		slog.WarnContext(ctx, "sync_user: storage check failed", "user", user.ID, "err", err)
	}
}

func (e Engine) fetchWindow() time.Duration {
	if e.FetchWindow == 0 {
		return fetchWindow
	}
	return e.FetchWindow
}

func (e Engine) repo() Repo {
	return e.PDS
}

func (e Engine) fetch(ctx context.Context, feedURL string) error {
	if e.Fetch == nil {
		return Pipeline{}.Fetch(ctx, feedURL)
	}
	return e.Fetch(ctx, feedURL)
}

func (e Engine) transaction() transaction {
	if e.Transaction == nil {
		return db.Transaction
	}
	return e.Transaction
}
