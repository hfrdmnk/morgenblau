package models

import (
	"context"
	"strconv"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/model"
)

type User struct {
	model.Model

	ID              int64     `json:"id"`
	DID             string    `json:"did" db:"did"`
	Handle          *string   `json:"handle"`
	PublicFollowing bool      `json:"public_following" db:",default"`
	Storage         *string   `json:"storage"`
	Password        string    `json:"-" db:"-"`
	RememberToken   *string   `json:"-"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`

	Subscriptions []Subscription `json:"subscriptions,omitzero" model:"has_many"`
	Saves         []Save         `json:"saves,omitzero" model:"has_many"`
}

const (
	StoragePublic     = "public"
	StorageSwitchable = "switchable"
	StorageMoving     = "moving"
	StoragePrivate    = "private"
)

func (u User) AuthIdentifier() string {
	return strconv.FormatInt(u.ID, 10)
}

func (u User) AuthPassword() string {
	return u.Password
}

func (u User) AuthRememberToken() string {
	if u.RememberToken == nil {
		return ""
	}

	return *u.RememberToken
}

func CurrentUser(ctx context.Context) *User {
	return auth.User[User](ctx)
}
