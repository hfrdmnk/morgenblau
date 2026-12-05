package transcripts

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"
	"golang.org/x/sync/singleflight"

	"app/actions"
	"app/models"
	"app/services"
	"app/youtube"
)

const (
	newVideoAge     = 48 * time.Hour
	newVideoRecheck = 6 * time.Hour
	recheck         = 7 * 24 * time.Hour
)

type transcript struct {
	Status   string        `json:"status"`
	Language string        `json:"language,omitempty"`
	Kind     string        `json:"kind,omitempty"`
	Cues     []youtube.Cue `json:"cues,omitempty"`
}

var flight singleflight.Group

func Store(r *web.Request) *web.Response {
	post, err := actions.FindFollowedPost(r, models.CurrentUser(r).ID, r.PathValue("slug"))
	if err != nil {
		return private(web.Fail(err))
	}
	if post == nil {
		return private(web.Abort(http.StatusNotFound))
	}
	videoID := youtube.VideoID(post.URL)
	if videoID == "" {
		return private(web.JSON(transcript{Status: models.TranscriptNone}))
	}

	row, err := model.Find[models.VideoTranscript](r, post.ID)
	switch {
	case err == nil && row.VideoID == videoID && !stale(row, post.PublishedAt, date.Now(r)):
		return answer(row)
	case err != nil && !db.IsNotFound(err):
		return private(web.Fail(err))
	}

	ctx := context.WithoutCancel(r)
	fetched, err, _ := flight.Do(strconv.FormatInt(post.ID, 10), func() (any, error) {
		return fetch(ctx, post.ID, videoID)
	})
	if err != nil {
		slog.WarnContext(r, "transcript fetch failed", "video", videoID, "err", err)
		return private(web.Abortf(http.StatusBadGateway, "transcript unavailable"))
	}
	return answer(fetched.(models.VideoTranscript))
}

func fetch(ctx context.Context, postID int64, videoID string) (models.VideoTranscript, error) {
	captions, err := services.From(ctx).Captions.Fetch(ctx, videoID)
	row := models.VideoTranscript{ID: postID, VideoID: videoID, Status: models.TranscriptNone, CheckedAt: date.Now(ctx).UTC()}
	switch {
	case errors.Is(err, youtube.ErrNoTranscript):
	case err != nil:
		return models.VideoTranscript{}, err
	default:
		raw, err := json.Marshal(captions)
		if err != nil {
			return models.VideoTranscript{}, err
		}
		row.Status, row.Transcript = models.TranscriptReady, new(string(raw))
	}
	if _, err := model.Upsert[models.VideoTranscript](ctx, []models.VideoTranscript{row}, []string{"feed_entry_id"}); err != nil {
		laravel.Report(ctx, fmt.Errorf("store transcript for video %s: %w", videoID, err))
	}
	return row, nil
}

func stale(row models.VideoTranscript, publishedAt *time.Time, now time.Time) bool {
	if row.Status == models.TranscriptReady {
		return false
	}
	window := recheck
	if publishedAt != nil && now.Sub(*publishedAt) < newVideoAge {
		window = newVideoRecheck
	}
	return now.Sub(row.CheckedAt) >= window
}

func answer(row models.VideoTranscript) *web.Response {
	if row.Status != models.TranscriptReady || row.Transcript == nil {
		return private(web.JSON(transcript{Status: models.TranscriptNone}))
	}
	var stored youtube.Transcript
	if err := json.Unmarshal([]byte(*row.Transcript), &stored); err != nil {
		return private(web.Fail(err))
	}
	return private(web.JSON(transcript{Status: models.TranscriptReady, Language: stored.Language, Kind: stored.Kind, Cues: stored.Cues}))
}

func private(res *web.Response) *web.Response {
	return res.WithHeader("Cache-Control", "private, no-store")
}
