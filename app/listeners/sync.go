package listeners

import (
	"context"
	"fmt"

	"go.laravel.com/queue"

	"app/actions"
	"app/events"
	"app/jobs"
)

func SyncOnSignIn(ctx context.Context, e events.ReaderSignedIn) error {
	if _, err := actions.StartReaderSyncForNewSession(ctx, e.UserID); err != nil {
		return fmt.Errorf("start the sign-in sync for reader %d: %w", e.UserID, err)
	}
	return nil
}

func SyncOnEntry(ctx context.Context, e events.ReaderEntered) error {
	if _, err := actions.StartReaderSync(ctx, e.UserID, events.SyncLogin); err != nil {
		return fmt.Errorf("start the entry sync for reader %d: %w", e.UserID, err)
	}
	return nil
}

func SyncOnRequest(ctx context.Context, e events.ReaderNeedsSync) error {
	if _, err := actions.StartReaderSync(ctx, e.UserID, e.Trigger); err != nil {
		return fmt.Errorf("start the %s sync for reader %d: %w", e.Trigger, e.UserID, err)
	}
	return nil
}

func FetchRequestedFeed(ctx context.Context, e events.FeedNeedsFetch) error {
	if _, err := queue.Dispatch(ctx, jobs.FetchFeed{RunID: e.RunID}); err != nil {
		return fmt.Errorf("queue the fetch for run %s: %w", e.RunID, err)
	}
	return nil
}
