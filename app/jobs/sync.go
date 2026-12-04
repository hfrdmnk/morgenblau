package jobs

import (
	"context"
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
	return syncengine.Engine{}.SyncReader(ctx, j.RunID)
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
	return syncengine.FetchForRun(ctx, j.RunID)
}

func (j FetchFeed) Failed(ctx context.Context, err error) error {
	return syncengine.FailRun(ctx, j.RunID)
}
