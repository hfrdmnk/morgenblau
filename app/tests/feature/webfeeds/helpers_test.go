package webfeeds_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/tests"
	"app/websource"
)

const page = "/__probe/page"

func newClient(t *testing.T) *laraveltest.Client {
	return tests.New(t, laraveltest.OptionFunc(func(t testing.TB, options *laravel.Options) {
		routes := options.Routes.Web
		options.Routes.Web = func(route *routing.Router, cfg *config.Config) {
			route.Get(page, func(r *web.Request) *web.Response {
				return inertia.Render("Error", inertia.Props{"status": 200})
			})
			routes(route, cfg)
		}
	}))
}

const publicBase = "https://app.example.com"

var testNow = time.Date(2026, 10, 10, 9, 0, 0, 0, time.UTC)

type generator struct {
	mu        sync.Mutex
	generated websource.Generated
	err       error
	setups    []string
	setupCtx  []context.Context
	during    func(ctx context.Context)
	outcomes  []websource.PollOutcome
	polls     int
}

func (g *generator) Setup(ctx context.Context, listingURL, anchorURL string, allowModel bool) (websource.Generated, error) {
	if g.during != nil {
		g.during(ctx)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.setups = append(g.setups, listingURL+"|"+anchorURL)
	g.setupCtx = append(g.setupCtx, ctx)
	return g.generated, g.err
}

func (g *generator) Poll(context.Context, json.RawMessage, websource.PollState) (websource.PollOutcome, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.polls++
	if len(g.outcomes) == 0 {
		return websource.PollOutcome{Verdict: websource.VerdictOK}, nil
	}
	out := g.outcomes[0]
	g.outcomes = g.outcomes[1:]
	return out, nil
}

func (g *generator) pollCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.polls
}

func day(d int) time.Time { return time.Date(2026, 10, d, 8, 0, 0, 0, time.UTC) }

func exampleGenerated() websource.Generated {
	return websource.Generated{
		Recipe:       json.RawMessage(`{"kind":"html","item":"article"}`),
		Title:        "Example Publication",
		SiteURL:      "https://news.example.com/",
		Health:       websource.HealthOK,
		HealthReason: "",
		Items: []websource.Item{
			{URL: "https://news.example.com/posts/second", Title: "Second post", Date: day(8), Excerpt: "The second one."},
			{URL: "https://news.example.com/posts/first", Title: "First post"},
		},
		Fingerprint: websource.Fingerprint{URLTemplate: "news.example.com/posts/*", DateFrac: 0.5, TitleShape: 1},
		Cost:        websource.Cost{Stages: []string{"heuristic"}},
	}
}

func install(client *laraveltest.Client, gen websource.Generator, perHour int) *websource.Service {
	svc := websource.NewService(gen, websource.Config{
		PublicBaseURL:      publicBase,
		PollInterval:       30 * time.Minute,
		GenerationsPerHour: perHour,
	})
	services.From(client.Context()).WebSources = svc
	return svc
}

func storedSource(t *testing.T, client *laraveltest.Client, id string) models.WebSource {
	t.Helper()
	src, err := model.Find[models.WebSource](client.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return src
}
