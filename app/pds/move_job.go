package pds

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/models"
	"app/readers"
)

const MovePause = 15 * time.Minute

type MoveToPrivate struct {
	RunID   string
	Resumed bool
}

func (MoveToPrivate) JobOptions() queue.Options {
	return queue.Options{Timeout: 30 * time.Minute}
}

func (j MoveToPrivate) Handle(ctx context.Context) error {
	run, err := model.Find[models.SyncRun](ctx, j.RunID)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load move run: %w", err)
	}
	if run.Kind != models.SyncRunMove || run.UserID == nil || run.Status == models.SyncRunDone || run.Status == models.SyncRunFailed {
		return nil
	}
	reader, err := model.Find[models.User](ctx, *run.UserID)
	if err != nil {
		return fmt.Errorf("load reader %d: %w", *run.UserID, err)
	}
	sess, err := readers.ResumeStoredSession(ctx, reader)
	if err != nil {
		return fmt.Errorf("move run %s: resume session: %w", j.RunID, err)
	}
	progressed, err := Move(ctx, &reader, sess, j.RunID)
	if err != nil && (progressed || !j.Resumed) {
		slog.WarnContext(ctx, "move: pausing after the reader's host refused a step", "run", j.RunID, "err", err)
		_, err = queue.Delay(MovePause).Dispatch(ctx, MoveToPrivate{RunID: j.RunID, Resumed: true})
	}
	if err != nil {
		return fmt.Errorf("move run %s: %w", j.RunID, err)
	}
	return nil
}

func (j MoveToPrivate) Failed(ctx context.Context, err error) error {
	now := date.Now(ctx)
	_, err = db.Table("sync_runs").WhereEq("id", j.RunID).WhereIn("status", []string{models.SyncRunPending, models.SyncRunRunning}).
		Update(ctx, db.Values{"status": models.SyncRunFailed, "finished_at": now, "updated_at": now})
	return err
}
