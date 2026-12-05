package syncengine

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/model"
	"go.laravel.com/task"

	"app/fetcher"
	"app/models"
)

type feedFetches struct {
	ctx     context.Context
	userID  int64
	fetch   func(ctx context.Context, feedURL string) error
	group   *task.Group
	slots   chan struct{}
	changed chan struct{}

	mu      sync.Mutex
	seen    map[string]struct{}
	pending map[string]struct{}
	late    map[string]string
	settled bool
}

func (e Engine) startFetches(ctx context.Context, userID int64) *feedFetches {
	return &feedFetches{
		ctx:     ctx,
		userID:  userID,
		fetch:   e.fetch,
		group:   task.NewGroup(ctx),
		slots:   make(chan struct{}, fetcher.WorkerPoolSize),
		changed: make(chan struct{}, 1),
		seen:    map[string]struct{}{},
		pending: map[string]struct{}{},
		late:    map[string]string{},
	}
}

func (f *feedFetches) add(feedURLs ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, feedURL := range feedURLs {
		if _, ok := f.seen[feedURL]; ok || f.settled {
			continue
		}
		f.seen[feedURL], f.pending[feedURL] = struct{}{}, struct{}{}
		f.group.Go(func(ctx context.Context) error {
			f.done(feedURL, f.run(ctx, feedURL))
			return nil
		})
	}
}

func (f *feedFetches) run(ctx context.Context, feedURL string) error {
	select {
	case f.slots <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-f.slots }()
	return f.fetch(ctx, feedURL)
}

func (f *feedFetches) done(feedURL string, err error) {
	if err != nil {
		slog.DebugContext(f.ctx, "sync_user: fetch failed", "url", feedURL, "err", err)
	}
	f.mu.Lock()
	delete(f.pending, feedURL)
	runID := f.late[feedURL]
	f.mu.Unlock()
	select {
	case f.changed <- struct{}{}:
	default:
	}
	if runID != "" {
		if err := finishFetch(context.WithoutCancel(f.ctx), runID, err); err != nil {
			laravel.Report(f.ctx, fmt.Errorf("close late fetch run %s: %w", runID, err))
		}
	}
}

func (f *feedFetches) settle(window time.Duration) int {
	timer := time.NewTimer(window)
	defer timer.Stop()
	for {
		f.mu.Lock()
		if len(f.pending) == 0 {
			f.settled = true
			f.mu.Unlock()
			return 0
		}
		f.mu.Unlock()
		select {
		case <-f.changed:
		case <-timer.C:
			return f.recordLate()
		}
	}
}

func (f *feedFetches) recordLate() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.settled = true
	urls := make([]string, 0, len(f.pending))
	for feedURL := range f.pending {
		urls = append(urls, feedURL)
	}
	feeds, err := model.Query[models.Feed]().WhereIn("feed_url", urls).Get(f.ctx)
	if err != nil {
		laravel.Report(f.ctx, fmt.Errorf("record late fetches; the digest stops waiting for them: %w", err))
		return 0
	}
	for _, feed := range feeds {
		run := models.SyncRun{UserID: &f.userID, FeedID: &feed.ID, Kind: models.SyncRunFetchFeed, Status: models.SyncRunRunning, StartedAt: date.Now(f.ctx)}
		if err := model.Create(f.ctx, &run); err != nil {
			laravel.Report(f.ctx, fmt.Errorf("record late fetch of %s: %w", feed.FeedURL, err))
			continue
		}
		f.late[feed.FeedURL] = run.ID
	}
	return len(feeds)
}

func (f *feedFetches) wait() {
	_ = f.group.Wait()
}
