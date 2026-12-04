package reading_test

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/tests"
	"app/youtube"
)

const videoID = "dQw4w9WgXcQ"

type captions struct {
	calls   atomic.Int32
	release chan struct{}
	result  youtube.Transcript
	err     error
}

func (c *captions) Fetch(ctx context.Context, id string) (youtube.Transcript, error) {
	c.calls.Add(1)
	if id != videoID {
		return youtube.Transcript{}, fmt.Errorf("fetched video %q, want the entry's own", id)
	}
	if c.release != nil {
		select {
		case <-c.release:
		case <-ctx.Done():
			return youtube.Transcript{}, ctx.Err()
		}
	}
	return c.result, c.err
}

var sampleTranscript = youtube.Transcript{Language: "en", Kind: youtube.KindManual, Cues: []youtube.Cue{
	{Start: 4220, Duration: 1180, Text: "This is a 3."},
	{Start: 6060, Duration: 4653, Text: "It is written at 28x28."},
}}

func video(t *testing.T, published time.Time, fetcher *captions) (*laraveltest.Client, *laraveltest.Client, models.FeedEntry) {
	t.Helper()
	client, reader, user := signedIn(t)
	services.From(client.Context()).Captions = fetcher
	entry := post(client, follow(client, user, "videos", nil), "video", published, func(e *models.FeedEntry) {
		e.URL, e.ContentType = "https://www.youtube.com/watch?v="+videoID, "video"
	})
	return client, reader, entry
}

func openTranscript(t *testing.T, reader *laraveltest.Client) (*webtest.Response, map[string]any) {
	t.Helper()
	return transcriptOf(t, reader, "video")
}

func transcriptOf(t *testing.T, reader *laraveltest.Client, slug string) (*webtest.Response, map[string]any) {
	t.Helper()
	res := reader.Get("/entry/" + slug).ReloadOnly("transcript")
	if res.Status != http.StatusOK {
		return res, nil
	}
	res.AssertHeader("Cache-Control", "private, no-store")
	return res, res.Prop[map[string]any]("transcript")
}

func stored(client *laraveltest.Client, entry models.FeedEntry, row models.VideoTranscript) {
	row.ID = entry.ID
	if err := model.Create(client.Context(), &row); err != nil {
		panic(err)
	}
}

func TestATranscriptIsFetchedOnceThenServedFromStorage(t *testing.T) {
	fetcher := &captions{result: sampleTranscript}
	_, reader, _ := video(t, testNow.Add(-30*day), fetcher)

	reader.Get("/entry/video").AssertPropMissing("transcript").LoadDeferredProps().AssertPropMissing("transcript")
	if got := fetcher.calls.Load(); got != 0 {
		t.Fatalf("YouTube fetches = %d before the reader asked for the transcript, want 0", got)
	}

	for range 2 {
		res, got := openTranscript(t, reader)
		res.AssertOK()
		cues, _ := got["cues"].([]any)
		if got["status"] != "ready" || got["language"] != "en" || got["kind"] != youtube.KindManual || len(cues) != 2 ||
			cues[1].(map[string]any)["text"] != "It is written at 28x28." || cues[1].(map[string]any)["start"] != float64(6060) {
			t.Fatalf("transcript = %v", got)
		}
	}
	if got := fetcher.calls.Load(); got != 1 {
		t.Fatalf("YouTube fetches = %d, want 1", got)
	}
}

func TestAMissingTranscriptIsAskedForAgainOnlyAfterItsWindow(t *testing.T) {
	cases := []struct {
		name               string
		published, checked time.Duration
		wantFetch          bool
	}{
		{"new video inside six hours", 5 * time.Hour, 5 * time.Hour, false},
		{"new video after six hours", 8 * time.Hour, 7 * time.Hour, true},
		{"old video after six hours", 30 * day, 7 * time.Hour, false},
		{"old video inside a week", 30 * day, 6 * day, false},
		{"old video after a week", 30 * day, 8 * day, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fetcher := &captions{err: youtube.ErrNoTranscript}
			client, reader, entry := video(t, testNow.Add(-tc.published), fetcher)
			stored(client, entry, models.VideoTranscript{VideoID: videoID, Status: models.TranscriptNone, CheckedAt: testNow.Add(-tc.checked)})

			if res, got := openTranscript(t, reader); res.Status != http.StatusOK || got["status"] != "none" {
				t.Fatalf("status = %d, body = %s", res.Status, res.Body)
			}
			if fetched := fetcher.calls.Load() == 1; fetched != tc.wantFetch {
				t.Fatalf("fetched = %v, want %v: auto captions appear some time after upload, so a new video without them is asked about again sooner", fetched, tc.wantFetch)
			}
		})
	}
}

func TestAStoredTranscriptOfAnotherVideoIsFetchedAgain(t *testing.T) {
	fetcher := &captions{result: sampleTranscript}
	client, reader, entry := video(t, testNow.Add(-30*day), fetcher)
	old := `{"language":"de","kind":"manual","cues":[{"start":0,"duration":1000,"text":"Ein anderes Video."}]}`
	stored(client, entry, models.VideoTranscript{VideoID: "aaaaaaaaaaa", Status: models.TranscriptReady, Transcript: &old, CheckedAt: testNow})

	if res, got := openTranscript(t, reader); res.Status != http.StatusOK || got["language"] != "en" || fetcher.calls.Load() != 1 {
		t.Fatalf("status = %d, transcript %v, fetches %d: the feed now links another video", res.Status, got, fetcher.calls.Load())
	}
	client.AssertDatabaseHas("video_transcripts", db.Values{"feed_entry_id": entry.ID, "video_id": videoID, "status": models.TranscriptReady})
}

func TestAVideoWithoutCaptionsIsRememberedSoTheNextOpenSkipsYouTube(t *testing.T) {
	fetcher := &captions{err: fmt.Errorf("%w: no captions", youtube.ErrNoTranscript)}
	client, reader, entry := video(t, testNow.Add(-30*day), fetcher)

	for range 2 {
		if res, got := openTranscript(t, reader); res.Status != http.StatusOK || got["status"] != "none" {
			t.Fatalf("status = %d, body = %s", res.Status, res.Body)
		}
	}
	if got := fetcher.calls.Load(); got != 1 {
		t.Fatalf("YouTube fetches = %d, want 1", got)
	}
	client.AssertDatabaseHas("video_transcripts", db.Values{"feed_entry_id": entry.ID, "status": models.TranscriptNone, "transcript": nil})
}

func TestAFailedTranscriptFetchIsUnavailableAndStoresNothing(t *testing.T) {
	for name, err := range map[string]error{
		"blocked":   fmt.Errorf("%w: bot check", youtube.ErrBlocked),
		"transient": fmt.Errorf("youtube: HTTP 503 from /youtubei/v1/player"),
	} {
		t.Run(name, func(t *testing.T) {
			client, reader, _ := video(t, testNow, &captions{err: err})

			if res, got := openTranscript(t, reader); res.Status != http.StatusOK || got["status"] != "unavailable" {
				t.Fatalf("status = %d, body = %s", res.Status, res.Body)
			}

			client.AssertDatabaseEmpty("video_transcripts")
		})
	}
}

func TestNothingIsFetchedForAReaderWhoDoesNotFollowTheFeed(t *testing.T) {
	fetcher := &captions{result: sampleTranscript}
	client, _, _ := video(t, testNow, fetcher)
	other := follow(client, client.Create(factories.User), "elsewhere", nil)
	unfollowed := post(client, other, "unfollowed-video", testNow, func(e *models.FeedEntry) {
		e.URL, e.ContentType = "https://www.youtube.com/watch?v="+videoID, "video"
	})
	reader, user, _ := tests.SignIn(t, client)
	client.Create(factories.Save.For("user", user), func(s *models.Save) { s.ItemURL = unfollowed.URL })

	for _, slug := range []string{"video", "unfollowed-video"} {
		if res, got := transcriptOf(t, reader, slug); res.Status != http.StatusOK || got["status"] != "none" {
			t.Fatalf("%s: status = %d, body = %s", slug, res.Status, res.Body)
		}
	}

	if fetcher.calls.Load() != 0 {
		t.Fatal("fetched a transcript for a reader who does not follow the feed (law 4)")
	}
	client.AssertDatabaseEmpty("video_transcripts")
}

func TestAnEntryThatIsNotAYouTubeVideoHasNoTranscript(t *testing.T) {
	fetcher := &captions{result: sampleTranscript}
	client, reader, entry := video(t, testNow, fetcher)
	if _, err := db.Table("feed_entries").WhereEq("id", entry.ID).Update(client.Context(), db.Values{"url": "https://video.example.com/watch?v=" + videoID}); err != nil {
		t.Fatal(err)
	}

	if res, got := openTranscript(t, reader); res.Status != http.StatusOK || got["status"] != "none" {
		t.Fatalf("status = %d, body = %s", res.Status, res.Body)
	}
	if fetcher.calls.Load() != 0 {
		t.Fatal("asked YouTube about a URL that is not a YouTube video")
	}
}

func TestConcurrentOpensShareOneTranscriptFetch(t *testing.T) {
	fetcher := &captions{result: sampleTranscript, release: make(chan struct{})}
	_, reader, _ := video(t, testNow, fetcher)
	page := reader.Get("/entry/video")

	var wg sync.WaitGroup
	codes := make(chan int, 5)
	for range 5 {
		wg.Go(func() { codes <- page.ReloadOnly("transcript").Status })
	}
	for deadline := time.Now().Add(5 * time.Second); fetcher.calls.Load() == 0 && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	close(fetcher.release)
	wg.Wait()
	close(codes)

	for code := range codes {
		if code != http.StatusOK {
			t.Errorf("status = %d, want 200", code)
		}
	}
	if got := fetcher.calls.Load(); got != 1 {
		t.Fatalf("YouTube fetches = %d, want 1", got)
	}
}
