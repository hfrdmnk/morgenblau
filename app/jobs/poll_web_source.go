package jobs

import (
	"context"
	"fmt"
	"time"

	"go.laravel.com/queue"

	"app/services"
	"app/websource"
)

type PollWebSource struct {
	SourceID     string
	CheckSection bool
}

func (PollWebSource) JobName() string { return "web-sources.poll" }

func (PollWebSource) JobOptions() queue.Options {
	return queue.Options{Timeout: websource.SetupTimeout + 2*time.Minute}
}

func (j PollWebSource) Handle(ctx context.Context) error {
	if err := services.From(ctx).WebSources.Poll(ctx, j.SourceID, j.CheckSection); err != nil {
		return fmt.Errorf("poll web source %s: %w", j.SourceID, err)
	}
	return nil
}
