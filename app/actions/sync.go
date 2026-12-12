package actions

import (
	"context"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/events"
	"app/jobs"
	"app/models"
	"app/pds"
)

const (
	SyncRunRetention = 5 * time.Minute
	staleRunAfter    = 10 * time.Minute
	staleMoveAfter   = pds.MovePause + time.Hour
)

var (
	activeRunStatuses   = []string{models.SyncRunPending, models.SyncRunRunning}
	finishedRunStatuses = []string{models.SyncRunDone, models.SyncRunFailed}
)

func StartReaderSync(ctx context.Context, userID int64, trigger events.SyncTrigger) (models.SyncRun, error) {
	return startReaderSync(ctx, userID, trigger, trigger == events.SyncManual || trigger == events.SyncRepair)
}

func StartReaderSyncForNewSession(ctx context.Context, userID int64) (models.SyncRun, error) {
	return startReaderSync(ctx, userID, events.SyncLogin, true)
}

func startReaderSync(ctx context.Context, userID int64, trigger events.SyncTrigger, wantsLaterPass bool) (models.SyncRun, error) {
	for {
		if err := failStaleRuns(ctx, db.Table("sync_runs").WhereEq("user_id", userID).WhereEq("kind", models.SyncRunSyncUser), staleRunAfter); err != nil {
			return models.SyncRun{}, err
		}
		active, err := readerSyncs(userID).WhereIn("status", activeRunStatuses).First(ctx)
		switch {
		case err == nil && wantsLaterPass && active.Status == models.SyncRunRunning:
			marked, err := db.Table("sync_runs").WhereEq("id", active.ID).WhereEq("status", models.SyncRunRunning).Update(ctx, db.Values{"rerun": true})
			if err != nil || marked > 0 {
				return active, err
			}
			continue
		case err == nil:
			return active, nil
		case !db.IsNotFound(err):
			return models.SyncRun{}, err
		}

		run, err := createReaderSync(ctx, userID, trigger)
		if db.IsUniqueViolation(err) {
			continue
		}
		if err != nil {
			return models.SyncRun{}, err
		}
		return run, nil
	}
}

func createReaderSync(ctx context.Context, userID int64, trigger events.SyncTrigger) (models.SyncRun, error) {
	label := string(trigger)
	run := models.SyncRun{
		UserID:    &userID,
		Kind:      models.SyncRunSyncUser,
		Trigger:   &label,
		Status:    models.SyncRunPending,
		StartedAt: date.Now(ctx),
	}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := model.Create(ctx, &run); err != nil {
			return err
		}
		_, err := queue.Dispatch(ctx, jobs.SyncReader{RunID: run.ID})
		return err
	})
	return run, err
}

func failStaleRuns(ctx context.Context, runs *db.Query, after time.Duration) error {
	now := date.Now(ctx)
	_, err := runs.
		WhereIn("status", activeRunStatuses).
		WhereLt("updated_at", now.Add(-after)).
		Update(ctx, db.Values{"status": models.SyncRunFailed, "finished_at": now, "updated_at": now})
	return err
}

func ActiveRun(ctx context.Context, userID int64) (*models.SyncRun, error) {
	run, err := newestFirst(model.Query[models.SyncRun]().WhereEq("user_id", userID).WhereNe("kind", models.SyncRunMove)).
		WhereIn("status", activeRunStatuses).
		WhereGe("updated_at", date.Now(ctx).Add(-staleRunAfter)).
		First(ctx)
	return optional(run, err)
}

func RunFor(ctx context.Context, userID int64, id string) (models.SyncRun, error) {
	return model.Query[models.SyncRun]().
		WhereEq("id", id).
		WhereEq("user_id", userID).
		WhereGroup(func(q *model.Builder[models.SyncRun]) *model.Builder[models.SyncRun] {
			return q.WhereIn("status", activeRunStatuses).OrWhereGe("finished_at", date.Now(ctx).Add(-SyncRunRetention))
		}).
		First(ctx)
}

func LatestSync(ctx context.Context, userID int64) (*models.SyncRun, error) {
	active, err := newestFirst(readerSyncs(userID)).
		WhereIn("status", activeRunStatuses).
		WhereGe("updated_at", date.Now(ctx).Add(-staleRunAfter)).
		First(ctx)
	if !db.IsNotFound(err) {
		return optional(active, err)
	}
	finished, err := newestFirst(readerSyncs(userID)).WhereIn("status", finishedRunStatuses).First(ctx)
	if err != nil {
		return optional(finished, err)
	}
	if finished.Status == models.SyncRunDone && finished.FinishedAt != nil && finished.FinishedAt.Before(date.Now(ctx).Add(-SyncRunRetention)) {
		return nil, nil
	}
	return &finished, nil
}

func StorageCheckFailed(ctx context.Context, reader *models.User) (bool, error) {
	if reader.Storage != nil {
		return false, nil
	}
	run, err := LatestSync(ctx, reader.ID)
	return run != nil && run.Status == models.SyncRunFailed, err
}

func PruneSyncRuns(ctx context.Context) error {
	cutoff := date.Now(ctx).Add(-SyncRunRetention)
	newerFinishedReaderSync := db.Table("sync_runs as newer").
		WhereColumn("newer.user_id", "=", "sync_runs.user_id").
		WhereEq("newer.kind", models.SyncRunSyncUser).
		WhereIn("newer.status", finishedRunStatuses).
		WhereColumn("newer.started_at", ">", "sync_runs.started_at")
	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := failStaleRuns(ctx, db.Table("sync_runs").WhereNe("kind", models.SyncRunMove), staleRunAfter); err != nil {
			return err
		}
		if err := failStaleRuns(ctx, db.Table("sync_runs").WhereEq("kind", models.SyncRunMove), staleMoveAfter); err != nil {
			return err
		}
		_, err := db.Table("sync_runs").
			WhereEq("status", models.SyncRunFailed).
			WhereLt("finished_at", cutoff).
			WhereGroup(func(q *db.Query) *db.Query {
				return q.WhereNotIn("kind", []string{models.SyncRunSyncUser, models.SyncRunMove}).
					OrWhereGroup(func(q *db.Query) *db.Query {
						return q.WhereEq("kind", models.SyncRunSyncUser).WhereExists(newerFinishedReaderSync)
					})
			}).
			Delete(ctx)
		if err != nil {
			return err
		}
		_, err = db.Table("sync_runs").WhereEq("status", models.SyncRunDone).WhereLt("finished_at", cutoff).Delete(ctx)
		return err
	})
}

func readerSyncs(userID int64) *model.Builder[models.SyncRun] {
	return model.Query[models.SyncRun]().WhereEq("user_id", userID).WhereEq("kind", models.SyncRunSyncUser)
}

func newestFirst(q *model.Builder[models.SyncRun]) *model.Builder[models.SyncRun] {
	return q.OrderByDesc("started_at").OrderByDesc("id")
}

func optional(run models.SyncRun, err error) (*models.SyncRun, error) {
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &run, nil
}
