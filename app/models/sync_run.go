package models

import (
	"time"

	"go.laravel.com/model"
)

const (
	SyncRunSyncUser  = "sync_user"
	SyncRunFetchFeed = "fetch_feed"
	SyncRunMove      = "move_to_private"

	SyncRunPending = "pending"
	SyncRunRunning = "running"
	SyncRunDone    = "done"
	SyncRunFailed  = "failed"
)

type SyncRun struct {
	model.Model

	ID         string     `json:"id" db:",ulid"`
	UserID     *int64     `json:"-"`
	FeedID     *int64     `json:"-"`
	Kind       string     `json:"kind"`
	Trigger    *string    `json:"trigger,omitempty"`
	Status     string     `json:"status" db:",default"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	Moved      int        `json:"moved" db:",default"`
	Total      int        `json:"total" db:",default"`
	CreatedAt  time.Time  `json:"-"`
	UpdatedAt  time.Time  `json:"-"`

	User *User `json:"-" model:"belongs_to"`
	Feed *Feed `json:"-" model:"belongs_to"`
}
