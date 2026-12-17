package models

import (
	"encoding/json/jsontext"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

const (
	WebSourceOK             = "ok"
	WebSourceNeedsAttention = "needs_attention"
	WebSourceBlockedBySite  = "blocked_by_site"
	WebSourceBroken         = "broken"
)

type WebSource struct {
	model.Model

	ID                  string                  `json:"id"`
	ListingKey          string                  `json:"-"`
	ListingURL          string                  `json:"listing_url" db:"listing_url"`
	SiteURL             string                  `json:"site_url" db:"site_url"`
	Title               string                  `json:"title" db:",default"`
	Recipe              db.JSON[jsontext.Value] `json:"-"`
	Health              string                  `json:"health"`
	HealthReason        string                  `json:"health_reason" db:",default"`
	SetupCost           db.JSON[jsontext.Value] `json:"-" db:",default"`
	CreatedByUserID     int64                   `json:"-" db:"created_by_user_id"`
	SetupAt             time.Time               `json:"setup_at"`
	SetupHealth         string                  `json:"-"`
	SetupHealthReason   string                  `json:"-" db:",default"`
	SetupSeq            int64                   `json:"-" db:",default"`
	SetupTriedAt        time.Time               `json:"-"`
	LastPolledAt        *time.Time              `json:"last_polled_at"`
	NextPollAt          *time.Time              `json:"next_poll_at"`
	Etag                *string                 `json:"-"`
	LastModified        *string                 `json:"-"`
	LinkSetHash         *string                 `json:"-"`
	ConsecutiveFailures int64                   `json:"consecutive_failures" db:",default"`
	LastCheckedAt       *time.Time              `json:"-"`
	AnchoredByUserID    *int64                  `json:"-" db:"anchored_by_user_id"`
	AnchoredAt          *time.Time              `json:"-"`
	OfferedAt           *time.Time              `json:"-"`
	ServedAt            *time.Time              `json:"-"`
	CreatedAt           time.Time               `json:"created_at"`
	UpdatedAt           time.Time               `json:"updated_at"`

	Items   []WebSourceItem   `json:"items,omitzero" model:"has_many"`
	Polls   []WebSourcePoll   `json:"polls,omitzero" model:"has_many"`
	Repairs []WebSourceRepair `json:"repairs,omitzero" model:"has_many"`
	Aliases []WebSourceAlias  `json:"aliases,omitzero" model:"has_many"`
}

type WebSourceAlias struct {
	model.Model

	ID          string `json:"listing_key" db:"listing_key"`
	WebSourceID string `json:"web_source_id"`
}

func (WebSourceAlias) TableName() string { return "web_source_aliases" }

type WebSourceItem struct {
	model.Model

	ID          int64      `json:"id"`
	WebSourceID string     `json:"web_source_id"`
	URL         string     `json:"url" db:"url"`
	Title       string     `json:"title"`
	PublishedAt *time.Time `json:"published_at"`
	Excerpt     string     `json:"excerpt" db:",default"`
	FirstSeenAt time.Time  `json:"first_seen_at"`
	History     bool       `json:"history" db:",default"`
	Position    int64      `json:"position"`
}

type WebSourcePoll struct {
	model.Model

	ID          int64             `json:"id"`
	WebSourceID string            `json:"web_source_id"`
	PolledAt    time.Time         `json:"polled_at"`
	ItemCount   int64             `json:"item_count"`
	URLs        db.JSON[[]string] `json:"urls" db:"urls"`
	Titles      db.JSON[[]string] `json:"titles"`
	URLTemplate string            `json:"url_template" db:"url_template"`
	DateFrac    float64           `json:"date_frac"`
	TitleShape  float64           `json:"title_shape"`
}

type WebSourceRepair struct {
	model.Model

	ID          int64     `json:"id"`
	WebSourceID string    `json:"web_source_id"`
	AttemptedAt time.Time `json:"attempted_at"`
	Cause       string    `json:"cause"`
	Outcome     string    `json:"outcome"`
	Step        string    `json:"step" db:",default"`
	Rule        string    `json:"rule" db:",default"`
	Reason      string    `json:"reason" db:",default"`
	UsedModel   bool      `json:"used_model" db:",default"`
	USD         float64   `json:"usd" db:"usd,default"`
}

type WebModelSpend struct {
	model.Model

	ID      int64     `json:"id"`
	SpentAt time.Time `json:"spent_at"`
	Kind    string    `json:"kind"`
	USD     float64   `json:"usd" db:"usd"`
}

func (WebModelSpend) TableName() string { return "web_model_spend" }
