package readers

import (
	"context"
	"errors"
	"log/slog"

	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"

	"app/atsession"
	"app/models"
	"app/newsletters"
	"app/profiles"
	"app/services"
)

type Profile struct {
	DID               string  `json:"did"`
	Handle            string  `json:"handle"`
	DisplayName       *string `json:"displayName"`
	Avatar            *string `json:"avatar"`
	IsAdmin           bool    `json:"isAdmin"`
	FeedbackEnabled   bool    `json:"feedbackEnabled"`
	NewsletterAddress *string `json:"newsletterAddress"`
}

func SharedProfile(ctx context.Context) any {
	sess := atsession.From(ctx)
	if sess == nil {
		return nil
	}
	return inertia.Once(func(ctx context.Context) (Profile, error) {
		return CurrentProfile(ctx), nil
	}).As("auth.user:" + sess.Data.AccountDID.String())
}

func SharedPublicFollowing(ctx context.Context) any {
	if atsession.From(ctx) == nil {
		return nil
	}
	return models.CurrentUser(ctx).PublicFollowing
}

func SharedStorage(ctx context.Context) any {
	if atsession.From(ctx) == nil {
		return nil
	}
	return models.CurrentUser(ctx).Storage
}

func CurrentProfile(ctx context.Context) Profile {
	user := models.CurrentUser(ctx)
	did := syntax.DID(user.DID)
	svc := services.From(ctx)
	found, err := svc.Profiles.Get(ctx, did)
	if err != nil {
		slog.WarnContext(ctx, "reader profile unavailable, showing the stored handle", "did", did, "err", err)
		found = profiles.Profile{DID: user.DID, Handle: storedHandle(user)}
	} else {
		rememberHandle(ctx, user, found.Handle)
	}
	isAdmin, _ := auth.Allows(ctx, user, ViewAdmin())
	return Profile{
		DID:               found.DID,
		Handle:            found.Handle,
		DisplayName:       found.DisplayName,
		Avatar:            profiles.AvatarPath(found),
		IsAdmin:           isAdmin,
		FeedbackEnabled:   svc.FeedbackTo != "",
		NewsletterAddress: newsletterAddress(ctx, user.ID),
	}
}

func newsletterAddress(ctx context.Context, userID int64) *string {
	address, err := newsletters.ProvisionAddress(ctx, userID)
	if err != nil {
		if !errors.Is(err, newsletters.ErrUnavailable) {
			slog.WarnContext(ctx, "newsletter address provisioning failed", "user_id", userID, "err", err)
		}
		return nil
	}
	return &address
}

func storedHandle(user *models.User) string {
	if user.Handle == nil {
		return user.DID
	}
	return *user.Handle
}

func rememberHandle(ctx context.Context, user *models.User, handle string) {
	if handle == "" || user.Handle != nil && *user.Handle == handle {
		return
	}
	stored := *user
	if err := model.Update(ctx, &stored, db.Values{"handle": handle}); err != nil {
		slog.WarnContext(ctx, "remember reader handle", "did", user.DID, "err", err)
	}
}
