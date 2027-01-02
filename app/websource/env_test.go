package websource

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/database/migrations"
	"app/models"
)

const (
	testBase = "https://app.example.com"
	testDID  = "did:plc:reader"
)

var testNow = time.Date(2026, 10, 10, 9, 0, 0, 0, time.UTC)

const exampleRecipe = `{"mode":"streams","setup":{"section_checked":true},"version":1}`

type pollCall struct {
	recipe json.RawMessage
	prev   PollState
}

type fakeGenerator struct {
	mu           sync.Mutex
	generated    Generated
	generatedFor map[string]Generated
	setupErr     error
	setups       []string
	anchors      []string
	allowModel   []bool
	setupCtxs    []context.Context
	outcomes     []PollOutcome
	pollErr      error
	polls        []pollCall
	beforeSetup  func(ctx context.Context)
	duringPoll   func()
}

func (f *fakeGenerator) Setup(ctx context.Context, listingURL, anchorURL string, allowModel bool) (Generated, error) {
	if f.beforeSetup != nil {
		f.beforeSetup(ctx)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.setups = append(f.setups, listingURL)
	f.anchors = append(f.anchors, anchorURL)
	f.allowModel = append(f.allowModel, allowModel)
	f.setupCtxs = append(f.setupCtxs, ctx)
	if g, ok := f.generatedFor[listingURL]; ok {
		return g, f.setupErr
	}
	return f.generated, f.setupErr
}

func (f *fakeGenerator) setupCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.setups)
}

func (f *fakeGenerator) Poll(_ context.Context, recipe json.RawMessage, prev PollState) (PollOutcome, error) {
	if f.duringPoll != nil {
		f.duringPoll()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.polls = append(f.polls, pollCall{recipe: canonical(recipe), prev: prev})
	if len(f.outcomes) == 0 {
		if f.pollErr != nil {
			return PollOutcome{}, f.pollErr
		}
		return PollOutcome{Verdict: VerdictOK}, nil
	}
	out := f.outcomes[0]
	if len(f.outcomes) > 1 {
		f.outcomes = f.outcomes[1:]
	}
	return out, f.pollErr
}

type testEnv struct {
	t       *testing.T
	client  *laraveltest.Client
	ctx     context.Context
	service *Service
	gen     *fakeGenerator
	users   map[string]int64
}

func newClient(t *testing.T) *laraveltest.Client {
	return laraveltest.New(t, testOptions(), testVars, laraveltest.RefreshDatabase)
}

func testOptions() laravel.Options {
	return laravel.Options{Drivers: []db.Driver{postgres.Driver}, Migrations: migrations.All}
}

var testVars = laraveltest.Env(map[string]string{
	"APP_ENV":           "testing",
	"CACHE_STORE":       "memory",
	"QUEUE_CONNECTION":  "sync",
	"SESSION_DRIVER":    "memory",
	"OTEL_SDK_DISABLED": "true",
})

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	return envFor(t, newClient(t))
}

func newCommittingTestEnv(t *testing.T) *testEnv {
	t.Helper()
	testDatabase := config.From(newClient(t).Context()).Database.URL
	env := envFor(t, laraveltest.New(t, testOptions(), testVars, laraveltest.Env(map[string]string{"DATABASE_URL": testDatabase})))
	t.Cleanup(func() {
		if _, err := db.Exec(context.WithoutCancel(env.ctx), `TRUNCATE users, feeds, web_sources, web_model_spend CASCADE`); err != nil {
			t.Error(err)
		}
	})
	return env
}

func envFor(t *testing.T, client *laraveltest.Client) *testEnv {
	t.Helper()
	client.TravelTo(testNow)
	env := &testEnv{t: t, client: client, ctx: client.Context(), gen: &fakeGenerator{generated: exampleGenerated()}, users: map[string]int64{}}
	env.service = NewService(env.gen, Config{PublicBaseURL: testBase, PollInterval: 30 * time.Minute, ModelDailyUSD: 1})
	return env
}

func (e *testEnv) advance(d time.Duration) { e.client.Travel(d) }

func (e *testEnv) now() time.Time { return e.client.Now().UTC() }

func (e *testEnv) uid(did string) int64 {
	e.t.Helper()
	if id, ok := e.users[did]; ok {
		return id
	}
	user := e.client.Create(factories.User, func(u *models.User) { u.DID = did })
	e.users[did] = user.ID
	return user.ID
}

func (e *testEnv) exec(query string, args ...any) {
	e.t.Helper()
	if _, err := db.Exec(e.ctx, query, args...); err != nil {
		e.t.Fatal(err)
	}
}

func (e *testEnv) count(query string, args ...any) int {
	e.t.Helper()
	n, err := db.SelectOne[int](e.ctx, query, args...)
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

func canonical(raw json.RawMessage) json.RawMessage {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return raw
	}
	out, err := json.Marshal(v)
	if err != nil {
		return raw
	}
	return out
}

func stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05Z") }

func stampPtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := stamp(*t)
	return &s
}

func day(d int) time.Time { return time.Date(2026, 10, d, 8, 0, 0, 0, time.UTC) }

func exampleGenerated() Generated {
	return Generated{
		Recipe:  json.RawMessage(exampleRecipe),
		Title:   "Example Publication",
		SiteURL: "https://news.example.com/",
		Health:  HealthOK,
		Items: []Item{
			{URL: "https://news.example.com/posts/third", Title: "Third post", Date: day(8), Excerpt: "The third one."},
			{URL: "https://news.example.com/posts/second", Title: "Second post", Excerpt: "No date on this one."},
			{URL: "https://news.example.com/posts/first", Title: "First post", Date: day(6)},
			{URL: "https://news.example.com/posts/third", Title: "Third post again"},
		},
		Fingerprint: Fingerprint{URLTemplate: "news.example.com/posts/*", DateFrac: 0.67, TitleShape: 1},
		Cost:        Cost{Stages: []string{"heuristic"}},
	}
}

type storedItem struct {
	url, title, excerpt, firstSeen string
	published                      *string
	history                        bool
}

func storedItemsOf(t *testing.T, env *testEnv, id string) map[string]storedItem {
	t.Helper()
	rows, err := storedItems(env.ctx, &models.WebSource{ID: id})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]storedItem{}
	for _, r := range rows {
		out[r.URL] = storedItem{url: r.URL, title: r.Title, excerpt: r.Excerpt, firstSeen: stamp(r.FirstSeenAt), published: stampPtr(r.PublishedAt), history: r.History}
	}
	return out
}

func subscribe(t *testing.T, env *testEnv, feedURL string, dids ...string) {
	t.Helper()
	feedID := addFeed(t, env, feedURL)
	if len(dids) == 0 {
		dids = []string{testDID}
	}
	for i, did := range dids {
		rkey, userID := fmt.Sprintf("3follow%d%d", feedID, i), env.uid(did)
		env.client.Create(factories.Subscription, func(s *models.Subscription) {
			s.UserID, s.FeedID, s.Rkey, s.AtURI = userID, feedID, rkey, "at://"+did+"/blue.morgen.feed.subscription/"+rkey
		})
	}
}

func addFeed(t *testing.T, env *testEnv, feedURL string) int64 {
	t.Helper()
	feedID, err := db.Table("feeds").WhereEq("feed_url", feedURL).Value[int64](env.ctx, "id")
	if db.IsNotFound(err) {
		return env.client.Create(factories.Feed, func(f *models.Feed) { f.FeedURL, f.SiteURL, f.Title = feedURL, nil, nil }).ID
	}
	if err != nil {
		t.Fatal(err)
	}
	return feedID
}

func canon(s string) string { return string(canonical(json.RawMessage(s))) }

func recipeOf(t *testing.T, env *testEnv, id string) string {
	t.Helper()
	row, err := findSource(env.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return string(canonical(row.Recipe.V))
}

func pollCount(t *testing.T, env *testEnv, id string) int {
	t.Helper()
	return env.count(`SELECT COUNT(*) FROM web_source_polls WHERE web_source_id = ?`, id)
}

func pollDueOn(env *testEnv, svc *Service) (int, error) {
	due, err := svc.DuePolls(env.ctx)
	if err != nil {
		return 0, err
	}
	polled := 0
	for _, p := range due {
		if err := svc.Poll(env.ctx, p.SourceID, p.CheckSection); err != nil {
			env.t.Logf("poll %s: %v", p.SourceID, err)
			continue
		}
		polled++
	}
	return polled, nil
}
