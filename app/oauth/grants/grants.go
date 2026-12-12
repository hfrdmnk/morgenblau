package grants

import (
	"context"
	"errors"
	"log/slog"
	"net/url"

	"github.com/bluesky-social/indigo/atproto/auth/oauth"
	"github.com/bluesky-social/indigo/atproto/syntax"

	"app/atsession"
	"app/oauth/localflow"
	"app/oauth/store"
)

type Flow struct {
	App      *oauth.ClientApp
	Client   *oauth.ClientConfig
	LocalPDS string
}

func (f Flow) Start(ctx context.Context, did syntax.DID, scope string) (authorize, state string, err error) {
	app, sessions := f.app([]string{"atproto", scope})
	if f.LocalPDS != "" {
		authorize, err = localflow.App{ClientApp: app, PDS: f.LocalPDS}.StartAuthFlow(ctx, did.String())
	} else {
		authorize, err = app.StartAuthFlow(ctx, did.String())
	}
	return authorize, sessions.state, err
}

func (f Flow) Finish(ctx context.Context, params url.Values) (*atsession.Session, func(context.Context), error) {
	app, _ := f.app(f.Client.Scopes)
	data, err := app.ProcessCallback(ctx, params)
	if err != nil {
		return nil, nil, err
	}
	sess, err := app.ResumeSession(ctx, data.AccountDID, data.SessionID)
	if err != nil {
		return nil, nil, err
	}
	revoke := func(ctx context.Context) {
		if err := app.Logout(ctx, data.AccountDID, data.SessionID); err != nil {
			slog.WarnContext(ctx, "import grant: revoke failed", "err", err)
		}
	}
	return atsession.WrapOAuth(sess), revoke, nil
}

func (f Flow) app(scopes []string) (*oauth.ClientApp, *sessions) {
	config := *f.Client
	config.Scopes = scopes
	app := *f.App
	app.Config = &config
	held := &sessions{}
	app.Store = held
	return &app, held
}

type sessions struct {
	store.Store
	state string
	data  *oauth.ClientSessionData
}

func (s *sessions) SaveAuthRequestInfo(ctx context.Context, info oauth.AuthRequestData) error {
	s.state = info.State
	return s.Store.SaveAuthRequestInfo(ctx, info)
}

func (s *sessions) SaveSession(_ context.Context, data oauth.ClientSessionData) error {
	s.data = &data
	return nil
}

func (s *sessions) GetSession(_ context.Context, did syntax.DID, sessionID string) (*oauth.ClientSessionData, error) {
	if s.data == nil || s.data.AccountDID != did || s.data.SessionID != sessionID {
		return nil, errors.New("import grant session not found")
	}
	return s.data, nil
}

func (s *sessions) DeleteSession(context.Context, syntax.DID, string) error {
	s.data = nil
	return nil
}
