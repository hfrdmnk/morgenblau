package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bluesky-social/indigo/atproto/atclient"
	"github.com/bluesky-social/indigo/atproto/auth/oauth"
	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/cache"
	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/atsession"
	"app/models"
)

const (
	AuthRequestTTL  = 10 * time.Minute
	sessionLockTTL  = time.Minute
	sessionLockWait = 30 * time.Second
)

var ErrAuthRequestExpired = errors.New("auth request expired")

type Store struct{}

var (
	_ oauth.ClientAuthStore   = Store{}
	_ atsession.PasswordStore = Store{}
)

func (Store) LockSession(ctx context.Context, did syntax.DID, sessionID string) (func(), error) {
	lock := cache.Lock(ctx, "atproto-session:"+did.String()+":"+sessionID, sessionLockTTL)
	if err := lock.Block(ctx, sessionLockWait); err != nil {
		return nil, fmt.Errorf("lock session: %w", err)
	}
	return func() {
		_, _ = lock.Release(context.WithoutCancel(ctx))
	}, nil
}

func (Store) SaveSession(ctx context.Context, sess oauth.ClientSessionData) error {
	user, err := Reader(ctx, sess.AccountDID)
	if err != nil {
		return err
	}
	_, _, err = model.UpdateOrCreate[models.OAuthSession](ctx,
		db.Values{"user_id": user.ID, "session_id": sess.SessionID},
		db.Values{"data": sess},
	)
	if err != nil {
		return fmt.Errorf("save session: %w", err)
	}
	return nil
}

func (Store) GetSession(ctx context.Context, did syntax.DID, sessionID string) (*oauth.ClientSessionData, error) {
	row, err := sessionRow[models.OAuthSession](ctx, did, sessionID)
	if err != nil {
		return nil, err
	}
	if row.Data.Value.AccountDID != did {
		return nil, errors.New("session not found: stored for another account")
	}
	return &row.Data.Value, nil
}

func (Store) DeleteSession(ctx context.Context, did syntax.DID, sessionID string) error {
	return deleteSession(ctx, did, sessionID)
}

func (Store) SavePasswordSession(ctx context.Context, sessionID string, data atclient.PasswordSessionData) error {
	if !atsession.IsDevSessionID(sessionID) {
		return errors.New("save password session: not a development session ID")
	}
	user, err := Reader(ctx, data.AccountDID)
	if err != nil {
		return err
	}
	_, _, err = model.UpdateOrCreate[models.PasswordSession](ctx,
		db.Values{"user_id": user.ID, "session_id": sessionID},
		db.Values{"data": data},
	)
	if err != nil {
		return fmt.Errorf("save password session: %w", err)
	}
	return nil
}

func (Store) GetPasswordSession(ctx context.Context, did syntax.DID, sessionID string) (*atclient.PasswordSessionData, error) {
	if !atsession.IsDevSessionID(sessionID) {
		return nil, errors.New("password session not found: not a development session ID")
	}
	row, err := sessionRow[models.PasswordSession](ctx, did, sessionID)
	if err != nil {
		return nil, err
	}
	if row.Data.Value.AccountDID != did {
		return nil, errors.New("password session not found: stored for another account")
	}
	return &row.Data.Value, nil
}

func (Store) DeletePasswordSession(ctx context.Context, did syntax.DID, sessionID string) error {
	return deleteSession(ctx, did, sessionID)
}

func (Store) SaveAuthRequestInfo(ctx context.Context, info oauth.AuthRequestData) error {
	now := date.Now(ctx)
	request := models.OAuthAuthRequest{
		ID:        info.State,
		Data:      crypt.NewEncrypted(info),
		ExpiresAt: now.Add(AuthRequestTTL),
		CreatedAt: now,
	}
	if err := model.Create(ctx, &request); err != nil {
		return fmt.Errorf("save auth request: %w", err)
	}
	return nil
}

func (Store) GetAuthRequestInfo(ctx context.Context, state string) (*oauth.AuthRequestData, error) {
	request, err := model.Find[models.OAuthAuthRequest](ctx, state)
	if err != nil {
		return nil, fmt.Errorf("auth request not found: %w", err)
	}
	if date.Now(ctx).After(request.ExpiresAt) {
		return nil, ErrAuthRequestExpired
	}
	return &request.Data.Value, nil
}

func (Store) DeleteAuthRequestInfo(ctx context.Context, state string) error {
	_, err := model.Query[models.OAuthAuthRequest]().WhereEq("state", state).Delete(ctx)
	return err
}

func (Store) DeleteExpiredAuthRequests(ctx context.Context) (int64, error) {
	return model.Query[models.OAuthAuthRequest]().WhereLt("expires_at", date.Now(ctx)).Delete(ctx)
}

func Reader(ctx context.Context, did syntax.DID) (models.User, error) {
	user, _, err := model.FirstOrCreate[models.User](ctx, db.Values{"did": did.String()}, nil)
	if err != nil {
		return models.User{}, fmt.Errorf("find or create reader: %w", err)
	}
	return user, nil
}

func sessionRow[T any](ctx context.Context, did syntax.DID, sessionID string) (T, error) {
	row, err := model.Query[T]().WhereIn("user_id", readerIDs(did)).WhereEq("session_id", sessionID).First(ctx)
	if err != nil {
		var zero T
		return zero, fmt.Errorf("session not found: %w", err)
	}
	return row, nil
}

func readerIDs(did syntax.DID) *db.Query {
	return db.Table("users").Select("id").WhereEq("did", did.String())
}

func deleteSession(ctx context.Context, did syntax.DID, sessionID string) error {
	_, err := model.Query[models.OAuthSession]().WhereIn("user_id", readerIDs(did)).WhereEq("session_id", sessionID).Delete(ctx)
	return err
}
