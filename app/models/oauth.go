package models

import (
	"time"

	"github.com/bluesky-social/indigo/atproto/atclient"
	"github.com/bluesky-social/indigo/atproto/auth/oauth"
	"go.laravel.com/crypt"
	"go.laravel.com/model"
)

type OAuthSession struct {
	model.Model

	ID        int64                                    `json:"id"`
	UserID    int64                                    `json:"user_id"`
	SessionID string                                   `json:"session_id"`
	Data      crypt.Encrypted[oauth.ClientSessionData] `json:"-"`
	CreatedAt time.Time                                `json:"created_at"`
	UpdatedAt time.Time                                `json:"updated_at"`
}

func (OAuthSession) TableName() string { return "oauth_sessions" }

type PasswordSession struct {
	model.Model

	ID        int64                                         `json:"id"`
	UserID    int64                                         `json:"user_id"`
	SessionID string                                        `json:"session_id"`
	Data      crypt.Encrypted[atclient.PasswordSessionData] `json:"-"`
	CreatedAt time.Time                                     `json:"created_at"`
	UpdatedAt time.Time                                     `json:"updated_at"`
}

func (PasswordSession) TableName() string { return "oauth_sessions" }

type OAuthAuthRequest struct {
	model.Model

	ID        string                                 `json:"state" db:"state"`
	Data      crypt.Encrypted[oauth.AuthRequestData] `json:"-"`
	ExpiresAt time.Time                              `json:"expires_at"`
	CreatedAt time.Time                              `json:"created_at"`
}

func (OAuthAuthRequest) TableName() string { return "oauth_auth_requests" }
