package actions

import (
	"context"
	"log/slog"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/atsession"
	"app/models"
	"app/pds"
)

type PrivateStorage struct {
	Storage      string          `json:"storage"`
	Sources      int             `json:"sources"`
	Saves        int             `json:"saves"`
	Standardfeed int             `json:"standardfeed"`
	Move         *models.SyncRun `json:"move"`
}

func StartMove(ctx context.Context, reader *models.User, sess *atsession.Session) (models.SyncRun, error) {
	storage := pds.StorageOf(reader)
	if storage == "" || storage == models.StoragePublic {
		var err error
		if storage, err = pds.DecideStorage(ctx, reader, sess); err != nil {
			slog.WarnContext(ctx, "move: storage check failed", "err", err)
			return models.SyncRun{}, upstream(upstreamPDSError)
		}
	}
	if storage != models.StorageSwitchable && storage != models.StorageMoving {
		return models.SyncRun{}, notFound()
	}
	if err := pds.BeginMove(ctx, reader, sess); err != nil {
		slog.WarnContext(ctx, "move: could not begin", "err", err)
		return models.SyncRun{}, upstream(upstreamPDSError)
	}
	for {
		run, err := newestFirst(moveRuns(reader.ID)).First(ctx)
		switch {
		case db.IsNotFound(err) || (err == nil && run.Status == models.SyncRunDone):
			run = models.SyncRun{UserID: &reader.ID, Kind: models.SyncRunMove, Status: models.SyncRunPending, StartedAt: date.Now(ctx)}
			err = dispatchMove(ctx, &run, func(ctx context.Context) (bool, error) {
				return true, model.Create(ctx, &run)
			})
			if db.IsUniqueViolation(err) {
				continue
			}
		case err == nil && run.Status == models.SyncRunFailed:
			var restarted bool
			err = dispatchMove(ctx, &run, func(ctx context.Context) (bool, error) {
				now := date.Now(ctx)
				updated, err := db.Table("sync_runs").WhereEq("id", run.ID).WhereEq("status", models.SyncRunFailed).
					Update(ctx, db.Values{"status": models.SyncRunPending, "finished_at": nil, "updated_at": now})
				restarted = updated > 0
				return restarted, err
			})
			if err == nil && !restarted {
				continue
			}
			run.Status = models.SyncRunPending
		}
		return run, err
	}
}

func dispatchMove(ctx context.Context, run *models.SyncRun, claim func(ctx context.Context) (bool, error)) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		claimed, err := claim(ctx)
		if err != nil || !claimed {
			return err
		}
		_, err = queue.Dispatch(ctx, pds.MoveToPrivate{RunID: run.ID})
		return err
	})
}

func PrivateStorageOf(ctx context.Context, reader *models.User) (PrivateStorage, error) {
	out := PrivateStorage{Storage: pds.StorageOf(reader)}
	subscriptions := func() *model.Builder[models.Subscription] {
		return model.Query[models.Subscription]().WhereEq("user_id", reader.ID)
	}
	var err error
	if out.Sources, err = subscriptions().WhereNe("kind", KindStandard).Count(ctx); err != nil {
		return out, err
	}
	if out.Standardfeed, err = subscriptions().WhereEq("kind", KindStandard).Count(ctx); err != nil {
		return out, err
	}
	if out.Saves, err = model.Query[models.Save]().WhereEq("user_id", reader.ID).Count(ctx); err != nil {
		return out, err
	}
	run, err := newestFirst(moveRuns(reader.ID)).First(ctx)
	if out.Move, err = optional(run, err); err != nil || out.Move == nil || out.Move.Status != models.SyncRunFailed || out.Move.Total > 0 {
		return out, err
	}
	out.Move.Total, err = stillPublic(ctx, reader.ID)
	return out, err
}

func stillPublic(ctx context.Context, userID int64) (int, error) {
	sources, err := model.Query[models.Subscription]().WhereEq("user_id", userID).WhereNe("kind", KindStandard).WhereLike("at_uri", "at://%", true).Count(ctx)
	if err != nil {
		return 0, err
	}
	saves, err := model.Query[models.Save]().WhereEq("user_id", userID).WhereLike("at_uri", "at://%", true).Count(ctx)
	return sources + saves, err
}

func moveRuns(userID int64) *model.Builder[models.SyncRun] {
	return model.Query[models.SyncRun]().WhereEq("user_id", userID).WhereEq("kind", models.SyncRunMove)
}
