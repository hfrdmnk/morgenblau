package listeners

import (
	"context"

	"go.laravel.com/queue"

	"app/actions"
	"app/events"
	"app/jobs"
)

func SyncOnSignIn(ctx context.Context, e events.ReaderSignedIn) error {
	_, err := actions.StartReaderSyncForNewSession(ctx, e.UserID)
	return err
}

func SyncOnEntry(ctx context.Context, e events.ReaderEntered) error {
	_, err := actions.StartReaderSync(ctx, e.UserID, events.SyncLogin)
	return err
}

func SyncOnRequest(ctx context.Context, e events.ReaderNeedsSync) error {
	_, err := actions.StartReaderSync(ctx, e.UserID, e.Trigger)
	return err
}

func FetchRequestedFeed(ctx context.Context, e events.FeedNeedsFetch) error {
	_, err := queue.Dispatch(ctx, jobs.FetchFeed{RunID: e.RunID})
	return err
}
