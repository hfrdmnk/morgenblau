package models

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

type Subscription struct {
	model.Model

	ID          int64             `json:"id"`
	UserID      int64             `json:"user_id"`
	FeedID      int64             `json:"feed_id"`
	Rkey        string            `json:"rkey"`
	AtURI       string            `json:"at_uri" db:"at_uri"`
	Kind        string            `json:"kind" db:",default"`
	SidecarRkey *string           `json:"sidecar_rkey"`
	Title       *string           `json:"title"`
	IsPrimary   bool              `json:"is_primary" db:",default"`
	Tags        db.JSON[[]string] `json:"tags" db:",default"`
	CreatedAt   time.Time         `json:"created_at"`
	UpdatedAt   time.Time         `json:"updated_at"`

	User *User `json:"user,omitzero" model:"belongs_to"`
	Feed *Feed `json:"feed,omitzero" model:"belongs_to"`
}

type Save struct {
	model.Model

	ID        int64             `json:"id"`
	UserID    int64             `json:"user_id"`
	Rkey      string            `json:"rkey"`
	AtURI     string            `json:"at_uri" db:"at_uri"`
	ItemURL   string            `json:"item_url" db:"item_url"`
	FeedURL   *string           `json:"feed_url" db:"feed_url"`
	Tags      db.JSON[[]string] `json:"tags" db:",default"`
	CreatedAt time.Time         `json:"created_at"`
	UpdatedAt time.Time         `json:"updated_at"`

	User *User `json:"user,omitzero" model:"belongs_to"`
}

type EntryOpen struct {
	model.Model

	ID                  int64     `json:"id"`
	UserID              int64     `json:"user_id"`
	FeedEntryID         *int64    `json:"feed_entry_id"`
	NewsletterMessageID *string   `json:"newsletter_message_id"`
	OpenedAt            time.Time `json:"opened_at"`
}
