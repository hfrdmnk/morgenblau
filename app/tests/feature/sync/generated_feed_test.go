package sync_test

import (
	"encoding/json"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/events"
	"app/models"
	"app/services"
	"app/tests"
)

func TestAGeneratedFeedIsFetchedInProcessAndKeepsItsUndatedHistory(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"PUBLIC_BASE_URL": "https://app.example.com"}))
	ctx := client.Context()
	user := client.Create(factories.User)
	now := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	source := client.Create(factories.WebSource, func(w *models.WebSource) {
		w.ID, w.ListingKey, w.ListingURL, w.SiteURL = "wsexample01", "news.example.com/", "https://news.example.com/", "https://news.example.com/"
		w.Title, w.Recipe, w.CreatedByUserID, w.SetupAt, w.SetupTriedAt = "Example Publication", db.NewJSON(json.RawMessage(`{"item":"article"}`)), user.ID, now, now
	})
	client.Create(factories.WebSourceItem, func(i *models.WebSourceItem) {
		i.WebSourceID, i.URL, i.Title, i.PublishedAt, i.FirstSeenAt, i.Position = source.ID, "https://news.example.com/posts/dated", "Dated post", &now, now, 0
	})
	client.Create(factories.WebSourceItem, func(i *models.WebSourceItem) {
		i.WebSourceID, i.URL, i.Title, i.History, i.FirstSeenAt, i.Position = source.ID, "https://news.example.com/posts/undated", "Undated post", true, now, 1
	})
	feedURL := services.From(ctx).WebSources.FeedURLPrefixes().Current + source.ID
	stored := catalogFeed(client, feedURL, func(f *models.Feed) { f.LastFetchedAt = &now })
	run := client.Create(factories.SyncRun, func(r *models.SyncRun) {
		r.UserID, r.FeedID, r.Kind, r.Status = &user.ID, &stored.ID, models.SyncRunFetchFeed, models.SyncRunPending
	})

	if err := event.Dispatch(ctx, events.FeedNeedsFetch{UserID: user.ID, FeedID: stored.ID, RunID: run.ID}); err != nil {
		t.Fatal(err)
	}

	if got := runOf(t, ctx, run.ID); got.Status != models.SyncRunDone {
		t.Fatalf("run = %s; the fetcher must read a generated feed in-process, since its public URL is this app", got.Status)
	}
	entries, err := model.Query[models.FeedEntry]().WhereEq("feed_id", stored.ID).Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	byURL := map[string]models.FeedEntry{}
	for _, e := range entries {
		byURL[e.URL] = e
	}
	if e, ok := byURL["https://news.example.com/posts/dated"]; !ok || e.PublishedAt == nil {
		t.Fatalf("dated entry = %+v, %v", e, ok)
	}
	if e, ok := byURL["https://news.example.com/posts/undated"]; !ok || e.PublishedAt != nil {
		t.Fatalf("undated entry = %+v, %v; generated-feed history stays undated on a later fetch, so no digest shows it", e, ok)
	}
	if after, err := model.Find[models.WebSource](ctx, source.ID); err != nil || after.ServedAt != nil {
		t.Fatalf("served_at = %v, %v; Morgenblau's own fetch must not count as an outside reader", after.ServedAt, err)
	}
}
