package atsession

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/bluesky-social/indigo/atproto/atclient"
	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/config"
	"go.laravel.com/str"

	"app/atxrpc"
	"app/safehttp"
)

const devSessionPrefix = "dev:"

var errDevSessionNotFound = errors.New("development session not found")

type DevConfig struct {
	PDS, Handle, Password string
}

func LoadDevConfig(env *config.Env) (*DevConfig, error) {
	if env.String("APP_ENV", "") != "local" || !env.Bool("DEV_LOGIN_ENABLED", false) {
		return nil, nil
	}
	cfg := &DevConfig{
		PDS:      env.Value("ATPROTO_PDS", "", devPDS),
		Handle:   env.Value("ATPROTO_HANDLE", "", devHandle),
		Password: env.String("ATPROTO_PASSWORD", ""),
	}
	if cfg.PDS == "" {
		return nil, errors.New("development login requires an HTTPS ATPROTO_PDS origin, or plain HTTP on loopback")
	}
	if cfg.Handle == "" || cfg.Password == "" {
		return nil, errors.New("development login requires ATPROTO_HANDLE and ATPROTO_PASSWORD")
	}
	return cfg, nil
}

func devPDS(raw string) (string, error) {
	origin := strings.TrimRight(raw, "/")
	u, err := url.Parse(origin)
	httpsOrigin := err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && u.Path == ""
	if _, _, loopbackErr := safehttp.LoopbackOrigin(origin); !httpsOrigin && loopbackErr != nil {
		return "", errors.New("isn't an HTTPS origin or a plain HTTP loopback origin")
	}
	return origin, nil
}

func devHandle(raw string) (string, error) {
	if _, err := syntax.ParseAtIdentifier(raw); err != nil {
		return "", errors.New("isn't a handle or DID")
	}
	return raw, nil
}

func IsDevSessionID(sessionID string) bool {
	return strings.HasPrefix(sessionID, devSessionPrefix)
}

type OAuthApp interface {
	OAuthResumer
	Logout(context.Context, syntax.DID, string) error
}

type PasswordStore interface {
	SavePasswordSession(ctx context.Context, sessionID string, data atclient.PasswordSessionData) error
	GetPasswordSession(ctx context.Context, did syntax.DID, sessionID string) (*atclient.PasswordSessionData, error)
	DeletePasswordSession(ctx context.Context, did syntax.DID, sessionID string) error
}

type Manager struct {
	app      OAuthApp
	dev      *DevConfig
	client   *http.Client
	store    PasswordStore
	cooldown *atxrpc.HostCooldown

	mu     sync.Mutex
	active *Data
}

func NewManager(app OAuthApp, dev *DevConfig, client *http.Client, store PasswordStore, cooldown *atxrpc.HostCooldown) *Manager {
	return &Manager{app: app, dev: dev, client: client, store: store, cooldown: cooldown}
}

func (m *Manager) DevEnabled() bool { return m != nil && m.dev != nil }

func (m *Manager) LoginDev(ctx context.Context) (*Session, error) {
	if !m.DevEnabled() {
		return nil, errors.New("development login disabled")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active != nil {
		reused, err := m.revalidate(ctx, *m.active)
		if reused != nil || err != nil {
			return reused, err
		}
		_ = m.store.DeletePasswordSession(ctx, m.active.AccountDID, m.active.SessionID)
		m.active = nil
	}
	client := m.devClient()
	var result struct {
		DID     string `json:"did"`
		Access  string `json:"accessJwt"`
		Refresh string `json:"refreshJwt"`
	}
	// LoginWithPasswordHost builds its own APIClient around the default HTTP client, so createSession goes through our guarded client here.
	// https://github.com/bluesky-social/indigo/blob/6017e7ee0a79/atproto/atclient/password_auth.go#L253-L255
	err := client.Post(ctx, "com.atproto.server.createSession", map[string]string{"identifier": m.dev.Handle, "password": m.dev.Password}, &result)
	if err != nil {
		return nil, errors.New("could not sign in to development PDS")
	}
	did, err := syntax.ParseDID(result.DID)
	if err != nil || result.Access == "" || result.Refresh == "" {
		return nil, errors.New("invalid development PDS session")
	}
	sessionID := devSessionPrefix + str.Random(26)
	data := atclient.PasswordSessionData{AccountDID: did, Host: m.dev.PDS, AccessToken: result.Access, RefreshToken: result.Refresh}
	if err := m.store.SavePasswordSession(ctx, sessionID, data); err != nil {
		return nil, fmt.Errorf("save development session: %w", err)
	}
	m.active = &Data{AccountDID: did, SessionID: sessionID}
	return m.passwordSession(data, sessionID), nil
}

func (m *Manager) revalidate(ctx context.Context, active Data) (*Session, error) {
	sess, err := m.resumeDev(ctx, active.AccountDID, active.SessionID)
	if err != nil {
		return nil, nil
	}
	var out any
	err = sess.APIClient().Get(ctx, "com.atproto.server.getSession", nil, &out)
	switch {
	case err == nil:
		return sess, nil
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case isRevoked(err):
		return nil, nil
	default:
		return nil, errors.New("could not validate development session")
	}
}

func isRevoked(err error) bool {
	var apiErr *atclient.APIError
	return errors.As(err, &apiErr) &&
		(apiErr.StatusCode == http.StatusBadRequest || apiErr.StatusCode == http.StatusUnauthorized) &&
		(apiErr.Name == "ExpiredToken" || apiErr.Name == "InvalidToken")
}

func (m *Manager) ResumeSession(ctx context.Context, did syntax.DID, sid string) (*Session, error) {
	if IsDevSessionID(sid) {
		return m.resumeDev(ctx, did, sid)
	}
	sess, err := m.app.ResumeSession(ctx, did, sid)
	if err != nil {
		return nil, err
	}
	return WrapOAuth(sess), nil
}

func (m *Manager) resumeDev(ctx context.Context, did syntax.DID, sid string) (*Session, error) {
	if !m.DevEnabled() {
		return nil, errDevSessionNotFound
	}
	data, err := m.store.GetPasswordSession(ctx, did, sid)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errDevSessionNotFound, err)
	}
	if data.AccountDID != did || data.Host != m.dev.PDS {
		return nil, errDevSessionNotFound
	}
	return m.passwordSession(*data, sid), nil
}

func (m *Manager) Logout(ctx context.Context, did syntax.DID, sid string) error {
	if !IsDevSessionID(sid) {
		return m.app.Logout(ctx, did, sid)
	}
	m.mu.Lock()
	if m.active != nil && m.active.AccountDID == did && m.active.SessionID == sid {
		m.active = nil
	}
	m.mu.Unlock()
	sess, resumeErr := m.resumeDev(ctx, did, sid)
	if err := m.store.DeletePasswordSession(ctx, did, sid); err != nil {
		return err
	}
	if resumeErr != nil {
		return nil
	}
	client := sess.APIClient()
	return client.Auth.(*atclient.PasswordAuth).Logout(ctx, client.Client)
}

func (m *Manager) passwordSession(data atclient.PasswordSessionData, sid string) *Session {
	client := m.devClient()
	client.AccountDID = &data.AccountDID
	client.Auth = &atclient.PasswordAuth{
		Session: data,
		RefreshCallback: func(ctx context.Context, refreshed atclient.PasswordSessionData) {
			if err := m.store.SavePasswordSession(ctx, sid, refreshed); err != nil {
				slog.WarnContext(ctx, "save refreshed development session", "err", err)
			}
		},
	}
	return NewPassword(client, sid)
}

func (m *Manager) devClient() *atclient.APIClient {
	client := atxrpc.New(m.dev.PDS, m.client, m.cooldown)
	client.Client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return client
}
