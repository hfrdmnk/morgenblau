package jobs

import (
	"context"
	"fmt"
	"time"

	"go.laravel.com/queue"

	"app/syncengine"
)

type SyncReader struct {
	RunID string
}

func (SyncReader) JobOptions() queue.Options {
	return queue.Options{Timeout: 20 * time.Minute}
}

func (j SyncReader) Handle(ctx context.Context) error {
	if err := (syncengine.Engine{}).SyncReader(ctx, j.RunID); err != nil {
		return fmt.Errorf("sync run %s: %w", j.RunID, err)
	}
	return nil
}

func (j SyncReader) Failed(ctx context.Context, err error) error {
	return syncengine.FailRun(ctx, j.RunID)
}

type FetchFeed struct {
	RunID string
}

func (FetchFeed) JobOptions() queue.Options {
	return queue.Options{Timeout: 5 * time.Minute}
}

func (j FetchFeed) Handle(ctx context.Context) error {
	if err := syncengine.FetchForRun(ctx, j.RunID); err != nil {
		return fmt.Errorf("fetch run %s: %w", j.RunID, err)
	}
	return nil
}

func (j FetchFeed) Failed(ctx context.Context, err error) error {
	return syncengine.FailRun(ctx, j.RunID)
}
