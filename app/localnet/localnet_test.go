package localnet

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bluesky-social/indigo/atproto/identity"
	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/config"

	"app/atidentity"
	"app/atsession"
	"app/atxrpc"
	"app/fetcher"
	"app/safehttp"
)

func env(values map[string]string) *config.Env {
	return config.NewEnv(values)
}

func TestLoadIsInertOutsideLocalOrWithoutPLC(t *testing.T) {
	for name, values := range map[string]map[string]string{
		"production": {"APP_ENV": "production", "PLC_URL": "http://localhost:2582", "ATPROTO_PDS": "http://localhost:2583", "FEED_FIXTURE_ORIGIN": "http://127.0.0.1:2584"},
		"testing":    {"APP_ENV": "testing", "PLC_URL": "http://localhost:2582", "ATPROTO_PDS": "http://localhost:2583"},
		"unset":      {"PLC_URL": "http://localhost:2582", "ATPROTO_PDS": "http://localhost:2583", "FEED_FIXTURE_ORIGIN": "http://127.0.0.1:2584"},
		"no PLC_URL": {"APP_ENV": "local", "ATPROTO_PDS": "http://localhost:2583", "FEED_FIXTURE_ORIGIN": "http://127.0.0.1:2584"},
	} {
		n, err := Load(env(values))
		if err != nil || n != nil {
			t.Errorf("%s: Load = %+v, %v; want nil, nil", name, n, err)
		}
	}
}

func TestLoadRejectsAnythingButLoopbackHTTPOrigins(t *testing.T) {
	for _, values := range []map[string]string{
		{"PLC_URL": "https://plc.example.com", "ATPROTO_PDS": "http://localhost:2583"},
		{"PLC_URL": "http://10.0.0.1:2582", "ATPROTO_PDS": "http://localhost:2583"},
		{"PLC_URL": "http://localhost", "ATPROTO_PDS": "http://localhost:2583"},
		{"PLC_URL": "http://localhost:2582/plc", "ATPROTO_PDS": "http://localhost:2583"},
		{"PLC_URL": "http://localhost:2582", "ATPROTO_PDS": "https://pds.example.com"},
		{"PLC_URL": "http://localhost:2582", "ATPROTO_PDS": "http://localhost:2583", "FEED_FIXTURE_ORIGIN": "https://feeds.example.com"},
		{"PLC_URL": "http://localhost:2582", "ATPROTO_PDS": "http://localhost:2583", "FEED_FIXTURE_ORIGIN": "http://10.0.0.1:2584"},
		{"PLC_URL": "http://localhost:2582", "ATPROTO_PDS": "http://localhost:2583", "FEED_FIXTURE_ORIGIN": "http://127.0.0.1"},
		{"PLC_URL": "http://localhost:2582", "ATPROTO_PDS": "http://localhost:2583", "FEED_FIXTURE_ORIGIN": "http://127.0.0.1:2584/feeds"},
	} {
		values["APP_ENV"] = "local"
		e := env(values)
		if n, _ := Load(e); e.Err() == nil {
			t.Errorf("%v: booted with %+v", values, n)
		}
	}
	e := env(map[string]string{"APP_ENV": "local", "PLC_URL": "http://localhost:2582"})
	if n, err := Load(e); err == nil {
		t.Errorf("a PLC_URL without ATPROTO_PDS: accepted %+v", n)
	}
}

func TestLocalAccountsResolveThroughTheSafeClient(t *testing.T) {
	const did = "did:plc:aaaaaaaaaaaaaaaaaaaaaaaa"
	pds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"did": did})
	}))
	defer pds.Close()
	plc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.TrimPrefix(r.URL.Path, "/") != did {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		ident := identity.Identity{
			DID:         syntax.DID(did),
			AlsoKnownAs: []string{"at://reader.test"},
			Services:    map[string]identity.ServiceEndpoint{"atproto_pds": {Type: "AtprotoPersonalDataServer", URL: pds.URL}},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ident.DIDDocument())
	}))
	defer plc.Close()
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer elsewhere.Close()

	n, err := Load(env(map[string]string{"APP_ENV": "local", "PLC_URL": plc.URL, "ATPROTO_PDS": pds.URL + "/"}))
	if err != nil || n == nil {
		t.Fatalf("Load = %+v, %v", n, err)
	}
	client := safehttp.NewClient(5*time.Second, 5, n.SafeHTTPOptions()...)

	ident, err := atidentity.Local(client, n.PLC, n.PDS, &atxrpc.HostCooldown{}).LookupHandle(context.Background(), "reader.test")
	if err != nil {
		t.Fatalf("LookupHandle: %v", err)
	}
	if ident.DID != did || ident.PDSEndpoint() != pds.URL {
		t.Errorf("identity = %s at %s, want %s at %s", ident.DID, ident.PDSEndpoint(), did, pds.URL)
	}
	if _, err := client.Get(elsewhere.URL); !errors.Is(err, safehttp.ErrBlockedAddress) {
		t.Errorf("Get another loopback port err = %v, want ErrBlockedAddress", err)
	}
}

func TestFeedFixturesReachOnlyTheFixtureOrigin(t *testing.T) {
	feed := func(title string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/rss+xml")
			_, _ = w.Write([]byte(`<?xml version="1.0"?><rss version="2.0"><channel><title>` + title + `</title><item><title>Item</title><guid>1</guid></item></channel></rss>`))
		}
	}
	decoy := httptest.NewServer(feed("Decoy"))
	defer decoy.Close()
	mux := http.NewServeMux()
	mux.Handle("/feed.xml", feed("Example Fixture Feed"))
	mux.Handle("/redirect.xml", http.RedirectHandler(decoy.URL+"/feed.xml", http.StatusFound))
	fixtures := httptest.NewServer(mux)
	defer fixtures.Close()

	values := map[string]string{"APP_ENV": "local", "PLC_URL": "http://localhost:2582", "ATPROTO_PDS": "http://localhost:2583", "FEED_FIXTURE_ORIGIN": fixtures.URL}
	n, err := Load(env(values))
	if err != nil || n == nil {
		t.Fatalf("Load = %+v, %v", n, err)
	}
	ctx := context.Background()
	f := fetcher.New(n.FeedFetchOptions()...)
	got, err := f.Fetch(ctx, fixtures.URL+"/feed.xml", fetcher.FeedState{})
	if err != nil || got.Feed.Title != "Example Fixture Feed" {
		t.Fatalf("Fetch fixture = %+v, %v", got, err)
	}
	client := safehttp.NewClient(5*time.Second, 5, n.SafeHTTPOptions()...)
	resp, err := client.Get(fixtures.URL + "/feed.xml")
	if err != nil {
		t.Fatalf("safe client Get fixture: %v", err)
	}
	_ = resp.Body.Close()

	for name, target := range map[string]string{
		"another loopback port":         decoy.URL + "/feed.xml",
		"a redirect off the fixture":    fixtures.URL + "/redirect.xml",
		"a private address":             "http://10.0.0.1/feed.xml",
		"the link-local metadata space": "http://169.254.169.254/feed.xml",
	} {
		if _, err := f.Fetch(ctx, target, fetcher.FeedState{}); !errors.Is(err, safehttp.ErrBlockedAddress) {
			t.Errorf("fetcher, %s: err = %v, want ErrBlockedAddress", name, err)
		}
		if _, err := client.Get(target); !errors.Is(err, safehttp.ErrBlockedAddress) {
			t.Errorf("safe client, %s: err = %v, want ErrBlockedAddress", name, err)
		}
	}

	values["APP_ENV"] = "production"
	production, err := Load(env(values))
	if err != nil {
		t.Fatalf("Load(production): %v", err)
	}
	if _, err := fetcher.New(production.FeedFetchOptions()...).Fetch(ctx, fixtures.URL+"/feed.xml", fetcher.FeedState{}); !errors.Is(err, safehttp.ErrBlockedAddress) {
		t.Errorf("production fetcher reached the fixture origin: err = %v, want ErrBlockedAddress", err)
	}
}

func TestCheckDevPDS(t *testing.T) {
	local := &Network{PLC: "http://localhost:2700", PDS: "http://localhost:2701", Ports: []int{2700, 2701}}
	for name, tc := range map[string]struct {
		dev   *atsession.DevConfig
		local *Network
		ok    bool
	}{
		"no dev login":             {ok: true},
		"https PDS":                {dev: &atsession.DevConfig{PDS: "https://pds.example.com"}, ok: true},
		"https PDS beside a run":   {dev: &atsession.DevConfig{PDS: "https://pds.example.com"}, local: local, ok: true},
		"the run's PDS":            {dev: &atsession.DevConfig{PDS: "http://127.0.0.1:2701"}, local: local, ok: true},
		"loopback without PLC_URL": {dev: &atsession.DevConfig{PDS: "http://localhost:2701"}},
		"loopback on another port": {dev: &atsession.DevConfig{PDS: "http://localhost:2799"}, local: local},
	} {
		if err := tc.local.CheckDevPDS(tc.dev); (err == nil) != tc.ok {
			t.Errorf("%s: err = %v, want ok %v", name, err, tc.ok)
		}
	}
}

func TestYouTubeOriginFollowsTheFixtureOrigin(t *testing.T) {
	var none *Network
	if got := none.YouTubeOrigin(); got != "https://www.youtube.com" {
		t.Errorf("without a run: %q", got)
	}
	if got := (&Network{FixtureOrigin: "http://127.0.0.1:2584"}).YouTubeOrigin(); got != "http://127.0.0.1:2584" {
		t.Errorf("with a fixture origin: %q", got)
	}
}
