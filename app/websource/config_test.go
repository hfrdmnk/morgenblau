package websource

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/config"

	"app/claude"
)

func TestPublicBaseURL(t *testing.T) {
	for _, tc := range []struct {
		name    string
		env     map[string]string
		want    string
		off     bool
		refused bool
	}{
		{"explicit", map[string]string{"PUBLIC_BASE_URL": "https://feeds.example.com/", "APP_ENV": "local"}, "https://feeds.example.com", false, false},
		{"explicit keeps a port", map[string]string{"PUBLIC_BASE_URL": "http://127.0.0.1:9000"}, "http://127.0.0.1:9000", false, false},
		{"explicit with a path", map[string]string{"PUBLIC_BASE_URL": "https://feeds.example.com/app", "APP_ENV": "local"}, "http://127.0.0.1:8123", false, true},
		{"explicit with credentials", map[string]string{"PUBLIC_BASE_URL": "https://user@feeds.example.com", "APP_ENV": "local"}, "http://127.0.0.1:8123", false, true},
		{"explicit not http", map[string]string{"PUBLIC_BASE_URL": "ftp://feeds.example.com", "APP_ENV": "local"}, "http://127.0.0.1:8123", false, true},
		{"production uses the OAuth client origin", map[string]string{"APP_ENV": "production", "BLUESKY_CLIENT_ID": "https://app.example.com/oauth-client-metadata.json"}, "https://app.example.com", false, false},
		{"production without a client id", map[string]string{"APP_ENV": "production"}, "", true, false},
		{"local uses the loopback port", map[string]string{"APP_ENV": "local"}, "http://127.0.0.1:8123", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := config.NewEnv(tc.env)
			got, err := PublicBaseURL(env, 8123)
			if (err != nil) != tc.off || got != tc.want {
				t.Errorf("publicBaseURL = %q, %v; want %q, feature off %v", got, err, tc.want, tc.off)
			}
			if refused := env.Err() != nil; refused != tc.refused {
				t.Errorf("boot refused = %v (%v), want %v", refused, env.Err(), tc.refused)
			}
		})
	}
}

func TestWebGeneratorAlwaysGeneratesAndUsesTheModelOnlyWithAKey(t *testing.T) {
	gen, model, err := NewGenerator(http.DefaultClient, claude.Config{})
	if err != nil || gen == nil || model {
		t.Fatalf("without a key: generator %v, model %v, err %v", gen, model, err)
	}
	gen, model, err = NewGenerator(http.DefaultClient, claude.Config{APIKey: "sk-ant-example"})
	if err != nil || gen == nil || !model {
		t.Fatalf("with a key: generator %v, model %v, err %v", gen, model, err)
	}
}

func TestModelCallsFitTheSetupDeadline(t *testing.T) {
	if worst := 3 * ModelCallTimeout; worst >= SetupTimeout {
		t.Errorf("a setup runs one round of judge votes and two induction rounds in a row, so model calls can take %v, want well under the %v setup deadline", worst, SetupTimeout)
	}
}

func TestWebModelDailyUSD(t *testing.T) {
	for raw, want := range map[string]float64{"": 1, "2.50": 2.5, "0": 0} {
		env := config.NewEnv(map[string]string{"WEB_MODEL_DAILY_USD": raw})
		if got := ModelDailyUSD(env); env.Err() != nil || got != want {
			t.Errorf("WEB_MODEL_DAILY_USD=%q: %v, %v; want %v", raw, got, env.Err(), want)
		}
	}
	for _, raw := range []string{"-1", "lots", "NaN", "Inf"} {
		env := config.NewEnv(map[string]string{"WEB_MODEL_DAILY_USD": raw})
		if ModelDailyUSD(env); env.Err() == nil {
			t.Errorf("WEB_MODEL_DAILY_USD=%q accepted", raw)
		}
	}
}

func TestPollInterval(t *testing.T) {
	for raw, want := range map[string]time.Duration{"45": 45 * time.Minute, "0": 0, "": 30 * time.Minute} {
		env := config.NewEnv(map[string]string{"WEB_POLL_INTERVAL_MINUTES": raw})
		if got := PollInterval(env); env.Err() != nil || got != want {
			t.Errorf("WEB_POLL_INTERVAL_MINUTES=%q: %v, %v; want %v", raw, got, env.Err(), want)
		}
	}
	env := config.NewEnv(map[string]string{"WEB_POLL_INTERVAL_MINUTES": "soon"})
	if PollInterval(env); env.Err() == nil || !strings.Contains(env.Err().Error(), "WEB_POLL_INTERVAL_MINUTES") {
		t.Errorf("WEB_POLL_INTERVAL_MINUTES=soon err = %v, want one naming the setting", env.Err())
	}
}

type fakeMessagesAPI struct {
	mu    sync.Mutex
	calls map[string]int
}

func (f *fakeMessagesAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body struct {
		OutputConfig struct {
			Effort string `json:"effort"`
		} `json:"output_config"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.mu.Lock()
	f.calls[body.OutputConfig.Effort]++
	f.mu.Unlock()
	reply := map[string]string{
		"high":   `{"pick":[0],"order":"date","none":false,"reason":"posts"}`,
		"medium": `{"item":"article.post","link":"h2 a","title":"h2","date":"time","reason":"cards"}`,
		"low":    `{"verdict":"healthy","reason":"posts"}`,
	}[body.OutputConfig.Effort]
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": "msg_test", "type": "message", "role": "assistant", "model": "claude-haiku-5-5",
		"content":     []map[string]any{{"type": "text", "text": reply}},
		"stop_reason": "end_turn",
		"usage":       map[string]any{"input_tokens": 100, "output_tokens": 10},
	})
}

func (f *fakeMessagesAPI) count(effort string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[effort]
}

func scatteredListing() string {
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="en"><head><title>Blog | Example Publication</title></head><body><main><div class="feed">`)
	for i, tone := range []string{"ocean", "forest", "desert", "glacier", "meadow", "canyon"} {
		fmt.Fprintf(&b, `<article class="post"><h2><a class="tone-%s" href="/blog/%s/story-number-%d">Story number %d from the example desk</a></h2><time datetime="2026-09-%02d"></time></article>`, tone, tone, i, i, 20-i)
	}
	b.WriteString(`</div></main></body></html>`)
	return b.String()
}

func TestWebGeneratorWiresEveryModelStepToClaude(t *testing.T) {
	api := &fakeMessagesAPI{calls: map[string]int{}}
	apiSrv := httptest.NewServer(api)
	t.Cleanup(apiSrv.Close)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/blog" {
			_, _ = io.WriteString(w, scatteredListing())
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(site.Close)

	gen, model, err := NewGenerator(site.Client(), claude.Config{APIKey: "sk-ant-example", BaseURL: apiSrv.URL})
	if err != nil || !model {
		t.Fatalf("generator: model %v, err %v", model, err)
	}
	setup, err := gen.Setup(context.Background(), site.URL+"/blog", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if api.count("high") != 3 || api.count("medium") == 0 || setup.Cost.USD == 0 {
		t.Fatalf("judge calls %d, induce calls %d, cost %+v; want the judge's three votes and induction through Claude",
			api.count("high"), api.count("medium"), setup.Cost)
	}
	if _, err := gen.Poll(newClient(t).Context(), setup.Recipe, PollState{CheckDue: true}); err != nil {
		t.Fatal(err)
	}
	if api.count("low") != 1 {
		t.Fatalf("weekly check calls = %d, want 1", api.count("low"))
	}
	anchored, err := gen.Setup(context.Background(), site.URL+"/blog", site.URL+"/blog/ocean/story-number-0", true)
	if err != nil || !anchored.AnchorOnPage || anchored.Confirm == nil {
		t.Fatalf("anchored setup = %+v, %v; want the anchor found and its check offered", anchored, err)
	}
	if c, err := anchored.Confirm(context.Background()); err != nil || !c.Agreed || c.USD == 0 || api.count("low") != 2 {
		t.Fatalf("anchor check = %+v, %v after %d low-effort calls; want one metered call through Claude", c, err, api.count("low"))
	}
}
