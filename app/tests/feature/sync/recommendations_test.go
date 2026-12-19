package sync_test

import (
	"net/http"
	"reflect"
	"testing"

	"go.laravel.com/eventtest"
	"go.laravel.com/model"

	"app/events"
	"app/lexicon"
	"app/models"
	"app/syncengine"
	"app/tests"
)

func recommendedItem(feedURL string) map[string]any {
	return map[string]any{"source": map[string]any{"$type": lexicon.SourceRSS, "feedUrl": feedURL}, "title": "Example Feed"}
}

func recommendations(items ...map[string]any) map[string]any {
	listed := make([]any, 0, len(items))
	for _, item := range items {
		listed = append(listed, item)
	}
	return map[string]any{
		"$type":       lexicon.Collection,
		"name":        "Recommendations",
		"description": "Sites worth reading.",
		"items":       listed,
		"createdAt":   "2026-11-01T08:00:00Z",
	}
}

func listedFeeds(t *testing.T, pds *tests.PDS) []string {
	t.Helper()
	record, ok := pds.Records(lexicon.Collection)[lexicon.OwnCollection]
	if !ok {
		t.Fatal("the recommendations record is gone from the PDS")
	}
	if record["description"] != "Sites worth reading." || record["name"] != "Recommendations" {
		t.Errorf("record = %v, want the rest of the record kept as the reader wrote it", record)
	}
	feeds := []string{}
	for _, item := range record["items"].([]any) {
		source := item.(map[string]any)["source"].(map[string]any)
		feedURL, _ := source["feedUrl"].(string)
		feeds = append(feeds, feedURL)
	}
	return feeds
}

func TestASyncDropsSourcesTheReaderStoppedFollowingFromTheirRecommendations(t *testing.T) {
	client := tests.New(t)
	_, user, pds := tests.SignIn(t, client)
	pds.Put(lexicon.Subscription, "3kept", rssRecord("http://kept.example.com/feed.xml"))
	pds.Put(lexicon.Subscription, "3other", rssRecord("https://other.example.com/feed.xml"))
	pds.Put(lexicon.Collection, lexicon.OwnCollection, recommendations(
		recommendedItem("https://kept.example.com/feed.xml"),
		recommendedItem("https://unfollowed.example.com/feed.xml"),
		recommendedItem("https://other.example.com/feed.xml"),
	))

	syncWith(t, client, user, syncengine.Engine{})

	want := []string{"https://kept.example.com/feed.xml", "https://other.example.com/feed.xml"}
	if got := listedFeeds(t, pds); !reflect.DeepEqual(got, want) {
		t.Fatalf("recommended feeds = %v, want %v: the unfollowed source dropped, an http follow still counting for its https item", got, want)
	}
	mirrored, err := model.Query[models.Collection]().WhereEq("user_id", user.ID).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(mirrored.Items.V) != 2 || mirrored.Items.V[1].Key != "https://other.example.com/feed.xml" {
		t.Errorf("mirrored items = %+v, want the two sources still followed", mirrored.Items.V)
	}
	if mirrored.Name == nil || *mirrored.Name != "Recommendations" || mirrored.Description == nil || *mirrored.Description != "Sites worth reading." {
		t.Errorf("mirrored name %v, description %v, want the record's own", mirrored.Name, mirrored.Description)
	}
}

func TestUnfollowingARecommendedSourceInMorgenblauDropsItFromTheRecommendations(t *testing.T) {
	client := tests.New(t)
	reader, user, pds := tests.SignIn(t, client)
	pds.Put(lexicon.Subscription, "3listed", rssRecord("https://listed.example.com/feed.xml"))
	pds.Put(lexicon.Subscription, "3kept", rssRecord("https://kept.example.com/feed.xml"))
	pds.Put(lexicon.Subscription, "3unlisted", rssRecord("https://unlisted.example.com/feed.xml"))
	pds.Put(lexicon.Collection, lexicon.OwnCollection, recommendations(
		recommendedItem("https://listed.example.com/feed.xml"),
		recommendedItem("https://kept.example.com/feed.xml"),
	))
	syncWith(t, client, user, syncengine.Engine{})
	dispatched := eventtest.New(client, eventtest.Only(events.ReaderNeedsSync{}))
	unfollow := func(rkey string) {
		t.Helper()
		tests.AssertRedirectedBackWithoutErrors(t, tests.InertiaJSON(t, reader.WithoutRedirects().From("http://localhost/sources"), http.MethodDelete, "/sources/"+rkey, nil))
	}
	repairs := func() int {
		count := 0
		for _, e := range dispatched.Dispatched[events.ReaderNeedsSync]() {
			if e.UserID == user.ID && e.Trigger == events.SyncRepair {
				count++
			}
		}
		return count
	}

	unfollow("3unlisted")
	if n := repairs(); n != 0 {
		t.Errorf("unfollowing a source the reader never recommended asked for %d syncs, want none", n)
	}

	unfollow("3listed")
	if n := repairs(); n != 1 {
		t.Fatalf("unfollowing a recommended source asked for %d syncs, want one", n)
	}
	syncWith(t, client, user, syncengine.Engine{})
	if got, want := listedFeeds(t, pds), []string{"https://kept.example.com/feed.xml"}; !reflect.DeepEqual(got, want) {
		t.Errorf("recommended feeds = %v, want %v once the sync the unfollow asked for ran", got, want)
	}
}
