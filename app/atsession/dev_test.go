package atsession

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/bluesky-social/indigo/atproto/atclient"
	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/config"

	"app/atxrpc"
)

func TestDevConfigRequiresExplicitLocalOptIn(t *testing.T) {
	for _, env := range []string{"", "production", "local"} {
		for _, enabled := range []string{"", "false", "true"} {
			t.Run(env+"/"+enabled, func(t *testing.T) {
				values := map[string]string{"APP_ENV": env, "DEV_LOGIN_ENABLED": enabled, "ATPROTO_PDS": "https://pds.example.com", "ATPROTO_HANDLE": "reader.example", "ATPROTO_PASSWORD": "example-app-password"}
				cfg, err := LoadDevConfig(config.NewEnv(values))
				if err != nil {
					t.Fatal(err)
				}
				if (cfg != nil) != (env == "local" && enabled == "true") {
					t.Fatalf("unexpected enabled state: %v", cfg != nil)
				}
			})
		}
	}
	for _, host := range []string{"", "http://pds.example.com", "https://user:password@pds.example.com", "https://pds.example.com/?token=secret"} {
		values := map[string]string{"APP_ENV": "local", "DEV_LOGIN_ENABLED": "true", "ATPROTO_PDS": host, "ATPROTO_HANDLE": "reader.example", "ATPROTO_PASSWORD": "example-app-password"}
		if _, err := LoadDevConfig(config.NewEnv(values)); err == nil {
			t.Errorf("accepted invalid PDS")
		}
	}
	values := map[string]string{"APP_ENV": "local", "DEV_LOGIN_ENABLED": "true", "ATPROTO_PDS": "https://pds.example.com", "ATPROTO_HANDLE": "reader.example"}
	if _, err := LoadDevConfig(config.NewEnv(values)); err == nil {
		t.Fatal("accepted missing password")
	}
}

func TestAMalformedDevLoginSettingRefusesToBoot(t *testing.T) {
	for name, values := range map[string]map[string]string{
		"opt-in":  {"APP_ENV": "local", "DEV_LOGIN_ENABLED": "maybe", "ATPROTO_PDS": "https://pds.example.com", "ATPROTO_HANDLE": "reader.example", "ATPROTO_PASSWORD": "example-app-password"},
		"PDS":     {"APP_ENV": "local", "DEV_LOGIN_ENABLED": "true", "ATPROTO_PDS": "http://pds.example.com", "ATPROTO_HANDLE": "reader.example", "ATPROTO_PASSWORD": "example-app-password"},
		"handle":  {"APP_ENV": "local", "DEV_LOGIN_ENABLED": "true", "ATPROTO_PDS": "https://pds.example.com", "ATPROTO_HANDLE": "not a handle", "ATPROTO_PASSWORD": "example-app-password"},
		"ignored": {"APP_ENV": "production", "DEV_LOGIN_ENABLED": "maybe"},
	} {
		env := config.NewEnv(values)
		cfg, _ := LoadDevConfig(env)
		if refused := env.Err() != nil; refused != (name != "ignored") || cfg != nil {
			t.Errorf("%s: config %+v, boot error %v", name, cfg, env.Err())
		}
	}
}

func TestDevConfigAcceptsPlainHTTPOnlyForALoopbackPDS(t *testing.T) {
	for host, ok := range map[string]bool{
		"http://localhost:2583":      true,
		"http://127.0.0.1:2583":      true,
		"http://[::1]:2583":          true,
		"http://pds.example.com":     false,
		"http://10.0.0.1:2583":       false,
		"http://localhost.example":   false,
		"http://localhost:2583/xrpc": false,
	} {
		values := map[string]string{"APP_ENV": "local", "DEV_LOGIN_ENABLED": "true", "ATPROTO_PDS": host, "ATPROTO_HANDLE": "reader.test", "ATPROTO_PASSWORD": "example-app-password"}
		cfg, err := LoadDevConfig(config.NewEnv(values))
		if (err == nil) != ok {
			t.Errorf("%s: err = %v, want accepted %v", host, err, ok)
		}
		if ok && (cfg == nil || cfg.PDS != host) {
			t.Errorf("%s: cfg = %+v", host, cfg)
		}
	}
}

type memoryPasswordStore struct {
	mu   sync.Mutex
	rows map[string]atclient.PasswordSessionData
}

func newMemoryPasswordStore() *memoryPasswordStore {
	return &memoryPasswordStore{rows: map[string]atclient.PasswordSessionData{}}
}

func (s *memoryPasswordStore) SavePasswordSession(_ context.Context, sid string, data atclient.PasswordSessionData) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows[data.AccountDID.String()+"|"+sid] = data
	return nil
}

func (s *memoryPasswordStore) GetPasswordSession(_ context.Context, did syntax.DID, sid string) (*atclient.PasswordSessionData, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := s.rows[did.String()+"|"+sid]
	if !ok {
		return nil, errors.New("not found")
	}
	return &data, nil
}

func (s *memoryPasswordStore) DeletePasswordSession(_ context.Context, did syntax.DID, sid string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.rows, did.String()+"|"+sid)
	return nil
}

func (s *memoryPasswordStore) tokens(did syntax.DID, sid string) (string, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data := s.rows[did.String()+"|"+sid]
	return data.AccessToken, data.RefreshToken
}

func TestDevSessionLoginRefreshLogout(t *testing.T) {
	var creates, refreshes, deletes atomic.Int32
	pds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/xrpc/com.atproto.server.createSession":
			creates.Add(1)
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if body["identifier"] != "reader.example" || body["password"] != "example-app-password" {
				t.Error("wrong login credentials")
			}
			_, _ = w.Write([]byte(`{"did":"did:plc:abcdefghijklmnopqrstuvwx","accessJwt":"expired","refreshJwt":"refresh-one"}`))
		case "/xrpc/com.atproto.server.refreshSession":
			refreshes.Add(1)
			if r.Header.Get("Authorization") != "Bearer refresh-one" {
				t.Error("wrong refresh token")
			}
			_, _ = w.Write([]byte(`{"did":"did:plc:abcdefghijklmnopqrstuvwx","accessJwt":"fresh","refreshJwt":"refresh-two"}`))
		case "/xrpc/com.atproto.server.deleteSession":
			deletes.Add(1)
			if r.Header.Get("Authorization") != "Bearer refresh-two" {
				t.Error("logout must use rotated refresh token")
			}
			_, _ = w.Write([]byte(`{}`))
		default:
			if r.Header.Get("Authorization") == "Bearer expired" {
				w.WriteHeader(400)
				_, _ = w.Write([]byte(`{"error":"ExpiredToken"}`))
				return
			}
			if r.Header.Get("Authorization") != "Bearer fresh" {
				t.Error("missing refreshed authentication")
			}
			_, _ = w.Write([]byte(`{"records":[]}`))
		}
	}))
	defer pds.Close()
	store := newMemoryPasswordStore()
	dev := &DevConfig{PDS: pds.URL, Handle: "reader.example", Password: "example-app-password"}
	m := NewManager(nil, dev, pds.Client(), store, &atxrpc.HostCooldown{})
	ctx := context.Background()
	sess, err := m.LoginDev(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(sess.Data.Scopes) != 0 || !sess.IsPassword() {
		t.Fatal("password authority must not fabricate OAuth scopes")
	}
	if !strings.HasPrefix(sess.Data.SessionID, "dev:") {
		t.Fatal("development session ID must be outside the OAuth base64url namespace")
	}
	if resumed, err := m.ResumeSession(ctx, sess.Data.AccountDID, sess.Data.SessionID); err != nil || (resumed.Data.AccountDID != sess.Data.AccountDID || resumed.Data.SessionID != sess.Data.SessionID) {
		t.Fatalf("development session did not resume: %v", err)
	}
	if _, err := m.ResumeSession(ctx, syntax.DID("did:plc:other"), sess.Data.SessionID); err == nil {
		t.Fatal("resumed as another DID")
	}
	if _, err := m.ResumeSession(ctx, sess.Data.AccountDID, sess.Data.SessionID+"wrong"); err == nil {
		t.Fatal("resumed with wrong session ID")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			var out any
			if err := sess.APIClient().Get(ctx, "com.atproto.repo.listRecords", nil, &out); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if access, refresh := store.tokens(sess.Data.AccountDID, sess.Data.SessionID); access != "fresh" || refresh != "refresh-two" {
		t.Fatalf("stored tokens = %q, %q; a refresh must persist the rotated tokens so another process resumes with them", access, refresh)
	}
	again, err := m.LoginDev(ctx)
	if err != nil || again.Data.SessionID != sess.Data.SessionID {
		t.Fatalf("repeat login did not reuse session: %v", err)
	}
	if creates.Load() != 1 || refreshes.Load() != 1 {
		t.Fatalf("creates=%d refreshes=%d", creates.Load(), refreshes.Load())
	}
	if err := m.Logout(ctx, sess.Data.AccountDID, sess.Data.SessionID); err != nil {
		t.Fatal(err)
	}
	if deletes.Load() != 1 {
		t.Fatal("logout did not revoke session")
	}
	if _, err := m.ResumeSession(ctx, sess.Data.AccountDID, sess.Data.SessionID); err == nil {
		t.Fatal("logged-out session resumed")
	}
	if _, err := NewManager(nil, nil, pds.Client(), store, &atxrpc.HostCooldown{}).LoginDev(ctx); err == nil {
		t.Fatal("disabled dev login succeeded")
	}
}

func TestDevSessionResumesInAnotherProcessFromTheStore(t *testing.T) {
	pds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/xrpc/com.atproto.server.createSession" {
			_, _ = w.Write([]byte(`{"did":"did:plc:abcdefghijklmnopqrstuvwx","accessJwt":"access","refreshJwt":"refresh"}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer access" {
			t.Error("resumed session lost its access token")
		}
		_, _ = w.Write([]byte(`{"records":[]}`))
	}))
	defer pds.Close()
	dev := &DevConfig{PDS: pds.URL, Handle: "reader.example", Password: "example-app-password"}
	store := newMemoryPasswordStore()
	ctx := context.Background()
	sess, err := NewManager(nil, dev, pds.Client(), store, &atxrpc.HostCooldown{}).LoginDev(ctx)
	if err != nil {
		t.Fatal(err)
	}

	worker := NewManager(nil, dev, pds.Client(), store, &atxrpc.HostCooldown{})
	resumed, err := worker.ResumeSession(ctx, sess.Data.AccountDID, sess.Data.SessionID)
	if err != nil {
		t.Fatalf("a second process could not resume the stored development session: %v", err)
	}
	if !resumed.IsPassword() || (resumed.Data.AccountDID != sess.Data.AccountDID || resumed.Data.SessionID != sess.Data.SessionID) {
		t.Fatalf("resumed = %+v, want the password session %+v", resumed.Data, sess.Data)
	}
	var out any
	if err := resumed.APIClient().Get(ctx, "com.atproto.repo.listRecords", nil, &out); err != nil {
		t.Fatal(err)
	}

	if _, err := NewManager(nil, dev, pds.Client(), newMemoryPasswordStore(), &atxrpc.HostCooldown{}).ResumeSession(ctx, sess.Data.AccountDID, sess.Data.SessionID); err == nil {
		t.Fatal("resumed a development session the store never held")
	}
	if _, err := NewManager(nil, nil, pds.Client(), store, &atxrpc.HostCooldown{}).ResumeSession(ctx, sess.Data.AccountDID, sess.Data.SessionID); err == nil {
		t.Fatal("resumed a development session with development login disabled")
	}
	other := &DevConfig{PDS: "https://pds.example.com", Handle: "reader.example", Password: "example-app-password"}
	if _, err := NewManager(nil, other, pds.Client(), store, &atxrpc.HostCooldown{}).ResumeSession(ctx, sess.Data.AccountDID, sess.Data.SessionID); err == nil {
		t.Fatal("resumed a development session against a PDS other than the configured one")
	}
}

func TestDevSessionPrefixCannotOccurInAnOAuthSessionID(t *testing.T) {
	if _, err := base64.RawURLEncoding.DecodeString(devSessionPrefix); err == nil {
		t.Fatalf("devSessionPrefix %q is valid base64url: Indigo's OAuth session IDs are base64url, so the prefix needs a character they cannot contain", devSessionPrefix)
	}
}

func TestDevLoginDoesNotForwardCredentialsOnRedirect(t *testing.T) {
	var leaked atomic.Bool
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked.Store(true)
		w.WriteHeader(401)
	}))
	defer destination.Close()
	pds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
	}))
	defer pds.Close()
	m := NewManager(nil, &DevConfig{PDS: pds.URL, Handle: "reader.example", Password: "example-app-password"}, pds.Client(), newMemoryPasswordStore(), &atxrpc.HostCooldown{})
	if _, err := m.LoginDev(context.Background()); err == nil {
		t.Fatal("redirect login succeeded")
	}
	if leaked.Load() {
		t.Fatal("forwarded credentials to redirect target")
	}
}

func TestDevLoginRecoversRevocationButNotTransientFailure(t *testing.T) {
	var status atomic.Int32
	var creates atomic.Int32
	pds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/xrpc/com.atproto.server.createSession" {
			creates.Add(1)
			_, _ = w.Write([]byte(`{"did":"did:plc:abcdefghijklmnopqrstuvwx","accessJwt":"access","refreshJwt":"refresh"}`))
			return
		}
		w.WriteHeader(int(status.Load()))
		_, _ = w.Write([]byte(`{"error":"InvalidToken"}`))
	}))
	defer pds.Close()
	m := NewManager(nil, &DevConfig{PDS: pds.URL, Handle: "reader.example", Password: "example-app-password"}, pds.Client(), newMemoryPasswordStore(), &atxrpc.HostCooldown{})
	ctx := context.Background()
	original, err := m.LoginDev(ctx)
	if err != nil {
		t.Fatal(err)
	}
	status.Store(500)
	if _, err := m.LoginDev(ctx); err == nil {
		t.Fatal("transient failure should not silently create a new session")
	}
	if creates.Load() != 1 {
		t.Fatal("created a session on transient failure")
	}
	status.Store(401)
	fresh, err := m.LoginDev(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Data.SessionID == original.Data.SessionID || creates.Load() != 2 {
		t.Fatal("revocation did not create a fresh session reference")
	}
	if _, err := m.ResumeSession(ctx, original.Data.AccountDID, original.Data.SessionID); err == nil {
		t.Fatal("old reference still valid")
	}
	if err := m.Logout(ctx, fresh.Data.AccountDID, fresh.Data.SessionID); err == nil {
		t.Fatal("expected upstream revocation failure")
	}
	if _, err := m.ResumeSession(ctx, fresh.Data.AccountDID, fresh.Data.SessionID); err == nil {
		t.Fatal("failed upstream logout retained local session")
	}
}
