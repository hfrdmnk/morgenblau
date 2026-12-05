package models

import (
	"time"

	"go.laravel.com/db"
)

type Feed struct {
	ID                  int64      `json:"id"`
	FeedURL             string     `json:"feed_url" db:"feed_url"`
	Kind                string     `json:"kind" db:",default"`
	SiteURL             *string    `json:"site_url" db:"site_url"`
	Title               *string    `json:"title"`
	Etag                *string    `json:"-"`
	LastModified        *string    `json:"-"`
	LastFetchedAt       *time.Time `json:"last_fetched_at"`
	IconURL             *string    `json:"icon_url" db:"icon_url"`
	IconFetchedAt       *time.Time `json:"-"`
	ConsecutiveFailures int64      `json:"consecutive_failures" db:",default"`
	LoneFailures        int64      `json:"-" db:",default"`
	NextFetchAt         *time.Time `json:"next_fetch_at"`
	OrphanedAt          *time.Time `json:"-"`
	ChannelGoneAt       *time.Time `json:"-"`
	HTTPSCheckedAt      *time.Time `json:"-" db:"https_checked_at"`
	ServesHTTPS         bool       `json:"-" db:"serves_https,default"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`

	Entries       []FeedEntry    `json:"entries,omitzero" model:"has_many"`
	Subscriptions []Subscription `json:"subscriptions,omitzero" model:"has_many"`
}

type FeedEntry struct {
	ID            int64                    `json:"id"`
	FeedID        int64                    `json:"feed_id"`
	GUID          string                   `json:"-" db:"guid"`
	Slug          string                   `json:"slug"`
	URL           string                   `json:"url" db:"url"`
	Title         *string                  `json:"title"`
	ContentHTML   *string                  `json:"-" db:"content_html"`
	ContentType   string                   `json:"content_type"`
	PublishedAt   *time.Time               `json:"published_at"`
	FetchedAt     time.Time                `json:"fetched_at"`
	Metadata      *db.JSON[map[string]any] `json:"-"`
	ExtractedBody *string                  `json:"-"`
	RecordCID     *string                  `json:"-" db:"record_cid"`

	Feed *Feed `json:"feed,omitzero" model:"belongs_to"`
}

func (FeedEntry) RouteKeyName() string { return "slug" }

type VideoTranscript struct {
	ID         int64     `json:"feed_entry_id" db:"feed_entry_id"`
	VideoID    string    `json:"video_id" db:"video_id"`
	Status     string    `json:"status"`
	Transcript *string   `json:"-"`
	CheckedAt  time.Time `json:"checked_at"`
}

const (
	TranscriptReady = "ready"
	TranscriptNone  = "none"
)
