package commands

import (
	"context"
	"log/slog"

	"go.laravel.com/queue"

	"app/jobs"
	"app/services"
)

func QueueWebSourcePolls(ctx context.Context) error {
	due, err := services.From(ctx).WebSources.DuePolls(ctx)
	if err != nil || len(due) == 0 {
		return err
	}
	polls := make([]jobs.PollWebSource, len(due))
	for i, d := range due {
		polls[i] = jobs.PollWebSource{SourceID: d.SourceID, CheckSection: d.CheckSection}
	}
	if _, err := queue.Bulk(ctx, polls); err != nil {
		return err
	}
	slog.InfoContext(ctx, "web source polls queued", "sources", len(polls))
	return nil
}
