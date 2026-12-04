package transcripts

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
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

type Transcript struct {
	Status   string        `json:"status"`
	Language string        `json:"language,omitempty"`
	Kind     string        `json:"kind,omitempty"`
	Cues     []youtube.Cue `json:"cues,omitempty"`
}

const unavailable = "unavailable"

var flight singleflight.Group

func Find(ctx context.Context, userID int64, slug string) (Transcript, error) {
	post, err := actions.FindReadablePost(ctx, userID, slug)
	if post == nil || !post.Followed {
		return Transcript{Status: models.TranscriptNone}, err
	}
	videoID := youtube.VideoID(post.URL)
	if videoID == "" {
		return Transcript{Status: models.TranscriptNone}, nil
	}

	row, err := model.Find[models.VideoTranscript](ctx, post.ID)
	switch {
	case err == nil && row.VideoID == videoID && !stale(row, post.PublishedAt, date.Now(ctx)):
		return answer(row)
	case err != nil && !db.IsNotFound(err):
		return Transcript{}, err
	}

	detached := context.WithoutCancel(ctx)
	fetched, err, _ := flight.Do(strconv.FormatInt(post.ID, 10), func() (any, error) {
		return fetch(detached, post.ID, videoID)
	})
	if err != nil {
		slog.WarnContext(ctx, "transcript fetch failed", "video", videoID, "err", err)
		return Transcript{Status: unavailable}, nil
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

func answer(row models.VideoTranscript) (Transcript, error) {
	if row.Status != models.TranscriptReady || row.Transcript == nil {
		return Transcript{Status: models.TranscriptNone}, nil
	}
	var stored youtube.Transcript
	if err := json.Unmarshal([]byte(*row.Transcript), &stored); err != nil {
		return Transcript{}, err
	}
	return Transcript{Status: models.TranscriptReady, Language: stored.Language, Kind: stored.Kind, Cues: stored.Cues}, nil
}
