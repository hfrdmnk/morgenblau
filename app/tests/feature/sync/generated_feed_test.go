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
	source := models.WebSource{
		ID: "wsexample01", ListingKey: "news.example.com/", ListingURL: "https://news.example.com/", SiteURL: "https://news.example.com/",
		Title: "Example Publication", Recipe: db.NewJSON(json.RawMessage(`{"item":"article"}`)),
		Health: models.WebSourceOK, SetupHealth: models.WebSourceOK, CreatedByUserID: user.ID, SetupAt: now, SetupTriedAt: now,
	}
	if err := model.Create(ctx, &source); err != nil {
		t.Fatal(err)
	}
	for i, item := range []models.WebSourceItem{
		{URL: "https://news.example.com/posts/dated", Title: "Dated post", PublishedAt: &now},
		{URL: "https://news.example.com/posts/undated", Title: "Undated post", History: true},
	} {
		item.WebSourceID, item.FirstSeenAt, item.Position = source.ID, now, int64(i)
		if err := model.Create(ctx, &item); err != nil {
			t.Fatal(err)
		}
	}
	feedURL := services.From(ctx).WebSources.FeedURLPrefixes().Current + source.ID
	stored := catalogFeed(client, feedURL, func(f *models.Feed) { f.LastFetchedAt = &now })
	run := runWith(t, client, models.SyncRun{UserID: &user.ID, FeedID: &stored.ID, Kind: models.SyncRunFetchFeed, Status: models.SyncRunPending})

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
