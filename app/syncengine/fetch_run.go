package syncengine

import (
	"context"
	"fmt"
	"log/slog"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

var activeStatuses = []string{models.SyncRunPending, models.SyncRunRunning}

func FetchForRun(ctx context.Context, runID string) error {
	run, err := model.Find[models.SyncRun](ctx, runID)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load fetch run: %w", err)
	}
	if run.Kind != models.SyncRunFetchFeed || run.FeedID == nil || isFinished(run.Status) {
		return nil
	}
	if _, err := db.Table("sync_runs").WhereEq("id", runID).Update(ctx, db.Values{"status": models.SyncRunRunning, "updated_at": date.Now(ctx)}); err != nil {
		return fmt.Errorf("start fetch run: %w", err)
	}
	feedURL, err := db.Table("feeds").WhereEq("id", *run.FeedID).Value[string](ctx, "feed_url")
	if err == nil {
		err = Pipeline{}.Fetch(ctx, feedURL)
	}
	if err != nil {
		slog.WarnContext(ctx, "fetch_feed failed", "feed", *run.FeedID, "err", err)
	}
	if err := finishFetch(ctx, runID, err); err != nil {
		return fmt.Errorf("close fetch run: %w", err)
	}
	return nil
}

func finishFetch(ctx context.Context, runID string, err error) error {
	status := models.SyncRunDone
	if err != nil {
		status = models.SyncRunFailed
	}
	_, updateErr := db.Table("sync_runs").WhereEq("id", runID).WhereIn("status", activeStatuses).Update(ctx, db.Values{
		"status":      status,
		"finished_at": date.Now(ctx),
		"updated_at":  date.Now(ctx),
	})
	return updateErr
}

func FailRun(ctx context.Context, runID string) error {
	_, err := db.Table("sync_runs").WhereEq("id", runID).WhereIn("status", activeStatuses).Update(ctx, db.Values{
		"status":      models.SyncRunFailed,
		"finished_at": date.Now(ctx),
		"updated_at":  date.Now(ctx),
	})
	return err
}
