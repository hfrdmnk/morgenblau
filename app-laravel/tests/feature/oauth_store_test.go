package feature_test

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bluesky-social/indigo/atproto/atclient"
	"github.com/bluesky-social/indigo/atproto/auth/oauth"
	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/db"

	"app/commands"
	"app/oauth/store"
	"app/tests"
)

func sampleSession(did syntax.DID, sid string) oauth.ClientSessionData {
	return oauth.ClientSessionData{
		AccountDID:              did,
		SessionID:               sid,
		HostURL:                 "https://service.example.com",
		AuthServerURL:           "https://as.example.com",
		AuthServerTokenEndpoint: "https://as.example.com/oauth/token",
		Scopes:                  []string{"atproto"},
		AccessToken:             "access-" + sid,
		RefreshToken:            "refresh-" + sid,
		DPoPPrivateKeyMultibase: "zfake",
	}
}

func sampleAuthRequest(state string) oauth.AuthRequestData {
	return oauth.AuthRequestData{
		State:                   state,
		AuthServerURL:           "https://as.example.com",
		Scopes:                  []string{"atproto"},
		RequestURI:              "urn:ietf:params:oauth:request_uri:" + state,
		AuthServerTokenEndpoint: "https://as.example.com/oauth/token",
		PKCEVerifier:            "verifier-" + state,
		DPoPAuthServerNonce:     "nonce",
		DPoPPrivateKeyMultibase: "zfake",
	}
}

func TestSavingASessionCreatesTheReaderItBelongsTo(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	in := sampleSession("did:plc:alice", "sid-1")

	if err := (store.Store{}).SaveSession(ctx, in); err != nil {
		t.Fatalf("SaveSession: %v", err)
	}

	client.AssertDatabaseCount("users", 1)
	client.AssertDatabaseHas("users", db.Values{"did": "did:plc:alice"})
	got, err := store.Store{}.GetSession(ctx, in.AccountDID, in.SessionID)
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if got.AccessToken != in.AccessToken || got.RefreshToken != in.RefreshToken || got.SessionID != in.SessionID {
		t.Errorf("round trip = %+v", got)
	}
}

func TestSessionsAreKeptPerReaderAndSessionID(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	s := store.Store{}
	a := sampleSession("did:plc:alice", "sid-1")
	b := sampleSession("did:plc:alice", "sid-2")
	other := sampleSession("did:plc:bob", "sid-1")
	for _, sess := range []oauth.ClientSessionData{a, b, other} {
		if err := s.SaveSession(ctx, sess); err != nil {
			t.Fatal(err)
		}
	}
	client.AssertDatabaseCount("users", 2)

	if err := s.DeleteSession(ctx, a.AccountDID, a.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetSession(ctx, a.AccountDID, a.SessionID); err == nil {
		t.Error("deleted session still present")
	}
	if _, err := s.GetSession(ctx, b.AccountDID, b.SessionID); err != nil {
		t.Errorf("the reader's other session went with it: %v", err)
	}
	if got, err := s.GetSession(ctx, other.AccountDID, other.SessionID); err != nil || got.AccountDID != other.AccountDID {
		t.Errorf("another reader's session with the same ID went with it: %v", err)
	}
	if _, err := s.GetSession(ctx, "did:plc:nobody", "sid-1"); err == nil {
		t.Error("an unknown reader resumed a session")
	}
}

func TestSavingASessionAgainReplacesItsTokens(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	in := sampleSession("did:plc:alice", "sid-1")
	if err := (store.Store{}).SaveSession(ctx, in); err != nil {
		t.Fatal(err)
	}
	in.AccessToken = "rotated"
	if err := (store.Store{}).SaveSession(ctx, in); err != nil {
		t.Fatalf("second SaveSession should upsert: %v", err)
	}

	got, err := store.Store{}.GetSession(ctx, in.AccountDID, in.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if got.AccessToken != "rotated" {
		t.Errorf("access token = %q, want rotated", got.AccessToken)
	}
	client.AssertDatabaseCount("oauth_sessions", 1)
}

func TestSessionMaterialIsEncryptedAtRest(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	in := sampleSession("did:plc:alice", "sid-1")
	if err := (store.Store{}).SaveSession(ctx, in); err != nil {
		t.Fatal(err)
	}
	if err := (store.Store{}).SaveAuthRequestInfo(ctx, sampleAuthRequest("state-1")); err != nil {
		t.Fatal(err)
	}

	for _, table := range []string{"oauth_sessions", "oauth_auth_requests"} {
		raw, err := db.Table(table).Value[string](ctx, "data")
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{in.AccessToken, in.RefreshToken, "verifier-state-1", "zfake"} {
			if strings.Contains(raw, secret) {
				t.Errorf("%s.data holds %q in plain text", table, secret)
			}
		}
	}
}

func TestAuthRequestsRoundTripAndDelete(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	s := store.Store{}
	if err := s.SaveAuthRequestInfo(ctx, sampleAuthRequest("state-1")); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetAuthRequestInfo(ctx, "state-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.State != "state-1" || got.PKCEVerifier != "verifier-state-1" {
		t.Errorf("round trip = %+v", got)
	}
	if err := s.DeleteAuthRequestInfo(ctx, "state-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetAuthRequestInfo(ctx, "state-1"); err == nil {
		t.Error("auth request still present after delete")
	}
	if _, err := s.GetAuthRequestInfo(ctx, "missing"); err == nil {
		t.Error("an unknown state returned an auth request")
	}
}

func TestExpiredAuthRequestsAreRefusedBeforeTheScheduleDeletesThem(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	s := store.Store{}
	if err := s.SaveAuthRequestInfo(ctx, sampleAuthRequest("stale")); err != nil {
		t.Fatal(err)
	}
	client.Travel(store.AuthRequestTTL - time.Minute)
	if err := s.SaveAuthRequestInfo(ctx, sampleAuthRequest("fresh")); err != nil {
		t.Fatal(err)
	}
	client.Travel(2 * time.Minute)

	if _, err := s.GetAuthRequestInfo(ctx, "stale"); err == nil {
		t.Error("an auth request past its 10 minutes was returned")
	}
	if err := commands.DeleteExpiredAuthRequests(ctx); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseMissing("oauth_auth_requests", db.Values{"state": "stale"})
	client.AssertDatabaseHas("oauth_auth_requests", db.Values{"state": "fresh"})
	if _, err := s.GetAuthRequestInfo(ctx, "fresh"); err != nil {
		t.Errorf("fresh auth request: %v", err)
	}
}

func TestTheSessionLockLetsOneRequestRefreshTheTokens(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	s := store.Store{}
	in := sampleSession("did:plc:alice", "sid-1")
	in.AccessToken = "stale"
	if err := s.SaveSession(ctx, in); err != nil {
		t.Fatal(err)
	}

	var refreshes atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			unlock, err := s.LockSession(ctx, in.AccountDID, in.SessionID)
			if err != nil {
				t.Error(err)
				return
			}
			defer unlock()
			current, err := s.GetSession(ctx, in.AccountDID, in.SessionID)
			if err != nil {
				t.Error(err)
				return
			}
			if current.AccessToken == "stale" {
				time.Sleep(20 * time.Millisecond)
				refreshes.Add(1)
				current.AccessToken = "fresh"
				if err := s.SaveSession(ctx, *current); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()

	if got := refreshes.Load(); got != 1 {
		t.Errorf("refreshes = %d, want 1: indigo does not coalesce refreshes, so two would race and one would get invalid_grant", got)
	}
}

func TestSessionLocksForDifferentSessionsDoNotWaitOnEachOther(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	s := store.Store{}
	held, err := s.LockSession(ctx, "did:plc:alice", "sid-1")
	if err != nil {
		t.Fatal(err)
	}
	defer held()

	done := make(chan error, 1)
	go func() {
		unlock, err := s.LockSession(context.WithoutCancel(ctx), "did:plc:bob", "sid-1")
		if err == nil {
			unlock()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("another reader's session waited on this reader's lock")
	}
}

func TestPasswordSessionsLiveBesideOAuthSessions(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	s := store.Store{}
	did := syntax.DID("did:plc:alice")
	data := atclient.PasswordSessionData{AccountDID: did, Host: "https://pds.example.com", AccessToken: "access", RefreshToken: "refresh"}

	if err := s.SavePasswordSession(ctx, "not-dev", data); err == nil {
		t.Fatal("saved a password session outside the dev: namespace, where it could shadow an OAuth session")
	}
	if err := s.SavePasswordSession(ctx, "dev:one", data); err != nil {
		t.Fatal(err)
	}
	data.AccessToken = "rotated"
	if err := s.SavePasswordSession(ctx, "dev:one", data); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetPasswordSession(ctx, did, "dev:one")
	if err != nil || got.AccessToken != "rotated" || got.Host != data.Host {
		t.Fatalf("GetPasswordSession = %+v, %v", got, err)
	}
	if _, err := s.GetPasswordSession(ctx, "did:plc:bob", "dev:one"); err == nil {
		t.Error("another reader resumed the password session")
	}
	if err := s.DeletePasswordSession(ctx, did, "dev:one"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetPasswordSession(ctx, did, "dev:one"); err == nil {
		t.Error("deleted password session still present")
	}
}
