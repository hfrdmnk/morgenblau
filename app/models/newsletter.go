package models

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

type NewsletterAddress struct {
	model.Model

	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	LocalPart string    `json:"local_part"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

const (
	NewsletterIdentityListID = "list_id"
	NewsletterIdentityFrom   = "from"
	NewsletterIdentityManual = "manual"

	NewsletterActive  = "active"
	NewsletterStopped = "stopped"
)

type NewsletterSource struct {
	model.Model

	ID              string            `json:"id" db:",ulid"`
	UserID          int64             `json:"user_id"`
	SourceKey       string            `json:"-"`
	IdentityKind    string            `json:"identity_kind"`
	IdentityValue   *string           `json:"identity_value"`
	Title           string            `json:"title"`
	SenderName      *string           `json:"sender_name"`
	SenderAddress   string            `json:"sender_address" db:",default"`
	Status          string            `json:"status" db:",default"`
	AcceptAfter     *time.Time        `json:"accept_after"`
	IsPrimary       bool              `json:"is_primary" db:",default"`
	Tags            db.JSON[[]string] `json:"tags" db:",default"`
	UnsubscribeURL  *string           `json:"unsubscribe_url" db:"unsubscribe_url"`
	FirstReceivedAt *time.Time        `json:"first_received_at"`
	LastReceivedAt  *time.Time        `json:"last_received_at"`
	CreatedAt       time.Time         `json:"created_at"`
	UpdatedAt       time.Time         `json:"updated_at"`
	DeletedAt       *time.Time        `json:"-"`
}

type NewsletterReceipt struct {
	model.Model

	ID                 string     `json:"id" db:",ulid"`
	UserID             int64      `json:"user_id"`
	EnvelopeFrom       string     `json:"-"`
	Recipient          string     `json:"-"`
	RecipientLocalPart string     `json:"-"`
	ReceivedAt         time.Time  `json:"received_at"`
	RawMIME            []byte     `json:"-" db:"raw_mime"`
	ReservedBytes      int64      `json:"-"`
	Attempts           int64      `json:"attempts" db:",default"`
	LastError          *string    `json:"-"`
	NextAttemptAt      *time.Time `json:"next_attempt_at"`
	CreatedAt          time.Time  `json:"created_at"`
}

type NewsletterMessage struct {
	model.Model

	ID                     string                     `json:"id" db:",ulid"`
	UserID                 int64                      `json:"user_id"`
	SourceID               string                     `json:"source_id"`
	Slug                   string                     `json:"slug"`
	DedupeKey              string                     `json:"-"`
	MessageID              *string                    `json:"-" db:"message_id"`
	Title                  *string                    `json:"title"`
	SenderName             *string                    `json:"sender_name"`
	SenderAddress          string                     `json:"sender_address" db:",default"`
	SentAt                 *time.Time                 `json:"sent_at"`
	ReceivedAt             time.Time                  `json:"received_at"`
	BodyHTMLBlocked        *string                    `json:"-" db:"body_html_blocked"`
	BodyHTMLRemote         *string                    `json:"-" db:"body_html_remote"`
	BodyText               *string                    `json:"-"`
	HasBlockedRemoteImages bool                       `json:"has_blocked_remote_images" db:",default"`
	RemoteImagesAllowed    bool                       `json:"remote_images_allowed" db:",default"`
	AttachmentSummary      *db.JSON[[]map[string]any] `json:"-"`
	StorageBytes           int64                      `json:"-" db:",default"`
	CreatedAt              time.Time                  `json:"created_at"`
	UpdatedAt              time.Time                  `json:"updated_at"`
}

type NewsletterInlineAsset struct {
	model.Model

	ID          string    `json:"token" db:"token,ulid"`
	UserID      int64     `json:"-"`
	MessageID   string    `json:"-" db:"message_id"`
	ContentID   string    `json:"-" db:"content_id"`
	MediaType   string    `json:"media_type"`
	Data        []byte    `json:"-"`
	ContentHash string    `json:"-"`
	CreatedAt   time.Time `json:"created_at"`
}

type NewsletterSave struct {
	model.Model

	ID        string            `json:"id" db:",ulid"`
	UserID    int64             `json:"user_id"`
	MessageID string            `json:"message_id" db:"message_id"`
	Tags      db.JSON[[]string] `json:"tags" db:",default"`
	CreatedAt time.Time         `json:"created_at"`
}
