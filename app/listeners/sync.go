package listeners

import (
	"context"
	"fmt"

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

func FetchRequestedFeed(e events.FeedNeedsFetch) jobs.FetchFeed {
	return jobs.FetchFeed{RunID: e.RunID}
}
