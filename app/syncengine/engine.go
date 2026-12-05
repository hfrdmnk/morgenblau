package syncengine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/task"

	"app/atprepo"
	"app/atsession"
	"app/fetcher"
	"app/models"
	"app/services"
)

const passTimeout = 5 * time.Minute

type Engine struct {
	PDS         Repo
	Fetch       func(ctx context.Context, feedURL string) error
	Transaction func(ctx context.Context, fn func(ctx context.Context) error) error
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
		receipt, err := e.pass(ctx, user)
		if err != nil {
			slog.WarnContext(ctx, "sync_user: failed", "user", user.ID, "err", err)
		}
		finished, err := e.finishSync(ctx, runID, receipt, err)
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

func (e Engine) pass(ctx context.Context, user models.User) (syncReceipt, error) {
	ctx, cancel := context.WithTimeout(ctx, passTimeout)
	defer cancel()
	sess, err := resumeReaderSession(ctx, user)
	if err != nil {
		return syncReceipt{}, fmt.Errorf("resume session: %w", err)
	}
	return e.reconcileAndFetch(ctx, user, sess)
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

func (e Engine) reconcileAndFetch(ctx context.Context, user models.User, sess *atsession.Session) (syncReceipt, error) {
	snapURLs, err := db.Table("feeds").
		WhereIn("id", db.Table("subscriptions").Select("feed_id").WhereEq("user_id", user.ID)).
		Pluck[string](ctx, "feed_url")
	if err != nil {
		return syncReceipt{}, err
	}

	var (
		addedMu       sync.Mutex
		addedFeedURLs []string
		receipt       syncReceipt
		subsErr       error
		savesErr      error
	)
	err = task.Run(ctx,
		func(ctx context.Context) error {
			moved, err := e.upgradeToHTTPS(ctx, user, sess)
			if err != nil {
				slog.WarnContext(ctx, "sync_user: https upgrade failed, the next sync retries", "user", user.ID, "err", err)
			}
			addedFeedURLs = append(addedFeedURLs, moved...)
			snapshotAt := date.Now(ctx)
			snapshot, err := readerSubscriptions(ctx, user.ID)
			if err != nil {
				return err
			}
			return task.Run(ctx,
				func(ctx context.Context) error {
					receipt.rss, receipt.standardfeed, subsErr = e.reconcileSubscriptions(ctx, user, sess, snapshot, snapshotAt, func(url string) {
						addedMu.Lock()
						addedFeedURLs = append(addedFeedURLs, url)
						addedMu.Unlock()
					})
					return nil
				},
				func(ctx context.Context) error {
					receipt.saves, savesErr = e.reconcileSaves(ctx, user, sess)
					return nil
				},
			)
		},
		func(ctx context.Context) error {
			e.fetchAll(ctx, snapURLs)
			return nil
		},
	)
	if err != nil {
		return receipt, err
	}

	e.fetchAll(ctx, notAlreadyFetched(addedFeedURLs, snapURLs))

	var reconcileErrs []error
	if subsErr != nil {
		reconcileErrs = append(reconcileErrs, fmt.Errorf("subscriptions reconcile: %w", subsErr))
	}
	if savesErr != nil {
		reconcileErrs = append(reconcileErrs, fmt.Errorf("saves reconcile: %w", savesErr))
	}
	return receipt, errors.Join(reconcileErrs...)
}

func notAlreadyFetched(added, fetched []string) []string {
	already := make(map[string]struct{}, len(fetched))
	for _, u := range fetched {
		already[u] = struct{}{}
	}
	var topUp []string
	for _, u := range added {
		if _, ok := already[u]; !ok {
			topUp = append(topUp, u)
		}
	}
	return topUp
}

func (e Engine) fetchAll(ctx context.Context, urls []string) {
	if len(urls) == 0 {
		return
	}
	_ = task.Each(ctx, urls, fetcher.WorkerPoolSize, func(ctx context.Context, url string) error {
		if err := e.fetch(ctx, url); err != nil {
			slog.DebugContext(ctx, "sync_user: fetch failed", "url", url, "err", err)
		}
		return nil
	})
}

func (e Engine) repo() Repo {
	if e.PDS == nil {
		return atprepo.SessionWriter{}
	}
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
