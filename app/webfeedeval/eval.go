package webfeedeval

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/mmcdole/gofeed"
	"go.laravel.com/task"

	"app/atidentity"
	"app/atxrpc"
	"app/claude"
	"app/feedfinder"
	"app/safehttp"
	"app/standardfeed"
	"app/webfeed"
	"app/websource"
)

type Options struct {
	Judge         string
	Concurrency   int
	Timeout       time.Duration
	Explain       bool
	SkipFeed      bool
	CacheDir      string
	SnapshotField bool
}

func (o *Options) Bind(fs *flag.FlagSet) {
	fs.StringVar(&o.Judge, "judge", "off", "model for unsure setups and recipe induction: off or haiku (reads ANTHROPIC_API_KEY)")
	fs.IntVar(&o.Concurrency, "concurrency", 4, "sites evaluated in parallel")
	fs.DurationVar(&o.Timeout, "timeout", 90*time.Second, "time budget per site")
	fs.BoolVar(&o.Explain, "explain", false, "log each site's candidates and setup record to stderr")
	fs.StringVar(&o.CacheDir, "cache", "", "replay responses from this directory and record new ones (tuning only)")
	fs.BoolVar(&o.SkipFeed, "skip-feed", false, "skip feed discovery to measure the DOM path alone (tuning only)")
	fs.BoolVar(&o.SnapshotField, "listing-snapshot-field", false, `serve each listing page from the site's "snapshot" file; feed probes, robots, sitemaps and articles stay live`)
}

func (o Options) check() error {
	if o.Judge != "off" && o.Judge != "haiku" {
		return fmt.Errorf("-judge %q: use off or haiku", o.Judge)
	}
	if o.Concurrency < 1 {
		return errors.New("-concurrency must be at least 1")
	}
	if o.Timeout <= 0 {
		return errors.New("-timeout must be positive")
	}
	return nil
}

type UsageError struct{ Err error }

func (e UsageError) Error() string { return e.Err.Error() }

type site struct {
	ID         string `json:"id"`
	ListingURL string `json:"listing_url"`
	Snapshot   string `json:"snapshot"`
}

type item struct {
	URL   string `json:"url"`
	Title string `json:"title"`
	Date  string `json:"date"`
}

type result struct {
	ID               string  `json:"id"`
	ListingURL       string  `json:"listing_url"`
	RecipeListingURL string  `json:"recipe_listing_url"`
	Mode             string  `json:"mode"`
	FeedURL          string  `json:"feed_url"`
	Health           string  `json:"health"`
	Items            []item  `json:"items"`
	JudgeCalls       int     `json:"judge_calls"`
	InduceCalls      int     `json:"induce_calls"`
	CostUSD          float64 `json:"cost_usd"`
	Error            string  `json:"error"`
}

type output struct {
	Results []result `json:"results"`
}

func readSites(path string) ([]site, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var sites []site
	if err := json.Unmarshal(raw, &sites); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return sites, nil
}

func Main(ctx context.Context, input string, opts Options, apiKey string, w io.Writer) error {
	if err := opts.check(); err != nil {
		return UsageError{err}
	}
	sites, err := readSites(input)
	if err != nil {
		return err
	}
	safe := safehttp.NewClient(opts.Timeout, 5)
	e := env{client: safe, standard: standardfeed.NewClient(atidentity.Guarded(safe), safe, &atxrpc.HostCooldown{})}
	if opts.CacheDir != "" {
		if err := os.MkdirAll(opts.CacheDir, 0o700); err != nil {
			return err
		}
		e.client = cachingDoer{dir: opts.CacheDir, next: e.client}
	}
	if opts.Judge == "haiku" {
		model, err := newModel(apiKey)
		if err != nil {
			return UsageError{err}
		}
		e.model = model
	}
	return run(ctx, sites, opts, e, w)
}

type env struct {
	client   webfeed.Doer
	standard feedfinder.StandardResolver
	model    webfeed.Model
}

func newModel(apiKey string) (webfeed.Model, error) {
	if apiKey == "" {
		return nil, errors.New("-judge haiku needs ANTHROPIC_API_KEY in the environment")
	}
	c, err := claude.New(claude.Config{APIKey: apiKey})
	if err != nil {
		return nil, err
	}
	return claudeModel{c}, nil
}

type claudeModel struct{ c *claude.Client }

func (m claudeModel) Complete(ctx context.Context, p webfeed.Prompt) (string, webfeed.Usage, error) {
	text, u, err := m.c.Complete(ctx, p.System, p.User, string(p.Effort))
	return text, webfeed.Usage{InputTokens: u.InputTokens, OutputTokens: u.OutputTokens, USD: u.USD}, err
}

func run(ctx context.Context, sites []site, opts Options, e env, w io.Writer) error {
	results, err := task.Map(ctx, sites, opts.Concurrency, func(ctx context.Context, s site) (result, error) {
		ctx, cancel := context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
		return evalSite(ctx, s, opts, e), nil
	})
	if err != nil {
		return err
	}
	return json.MarshalEncode(jsontext.NewEncoder(w, jsontext.WithIndent(" ")), output{Results: results})
}

func evalSite(ctx context.Context, s site, opts Options, e env) result {
	r := result{ID: s.ID, ListingURL: s.ListingURL, Mode: "none", Items: []item{}}
	client := e.client
	if opts.SnapshotField && s.Snapshot != "" {
		body, err := os.ReadFile(s.Snapshot)
		if err != nil {
			r.Health, r.Error = "failed", "snapshot: "+err.Error()
			return r
		}
		client = snapshotDoer{listingURL: s.ListingURL, body: body, next: client}
	}
	if opts.Explain {
		gets := &countingDoer{next: client}
		client = gets
		defer func() {
			slog.Info("fetches", "id", s.ID, "requests", gets.requests.Load(), "bytes", gets.bytes.Load())
		}()
	}
	if !opts.SkipFeed {
		finder := feedfinder.New(client)
		if e.standard != nil {
			finder = finder.WithStandardResolver(e.standard)
		}
		cands, err := finder.Resolve(ctx, s.ListingURL)
		if err != nil {
			r.Health, r.Error = "failed", "discovery: "+err.Error()
			return r
		}
		if len(cands) > 0 {
			return feedRoute(ctx, client, r, cands)
		}
	}
	res, err := webfeed.Setup(ctx, s.ListingURL, webfeed.Options{Client: client, Model: e.model})
	if err != nil {
		r.Health, r.Error = "failed", err.Error()
		return r
	}
	if opts.Explain {
		explain(s, res)
	}
	r.Health = string(websource.SetupHealth(res))
	r.RecipeListingURL = res.Recipe.ListingURL
	u := res.Recipe.Setup.ModelUsage()
	r.JudgeCalls, r.InduceCalls, r.CostUSD = u.JudgeCalls, u.Calls-u.JudgeCalls, u.USD
	for _, it := range res.Items {
		r.Items = append(r.Items, item{URL: it.URL, Title: it.Title, Date: formatDate(it.Date)})
	}
	if len(r.Items) > 0 {
		r.Mode = string(res.Recipe.Mode)
		if res.Recipe.Mode == webfeed.ModeSitemap {
			r.FeedURL = res.Recipe.FeedURL
		}
	}
	return r
}

func feedRoute(ctx context.Context, client webfeed.Doer, r result, cands []feedfinder.Candidate) result {
	var firstErr error
	for _, c := range cands {
		if c.Kind != "" || c.FeedURL == "" {
			continue
		}
		items, err := feedItems(ctx, client, c.FeedURL)
		if err == nil && len(items) > 0 {
			r.Mode, r.FeedURL, r.Health, r.Items = "feed", c.FeedURL, string(websource.HealthOK), items
			return r
		}
		if firstErr == nil {
			firstErr = err
			if err == nil {
				firstErr = errors.New("feed has no items")
			}
		}
	}
	first := cands[0]
	if first.Kind == "standardfeed" {
		r.Mode, r.FeedURL, r.Health = "standardfeed", first.Publication, string(websource.HealthOK)
		return r
	}
	if firstErr == nil {
		firstErr = errors.New("no readable feed among the candidates")
	}
	r.Mode, r.FeedURL, r.Health, r.Error = "feed", first.FeedURL, "failed", firstErr.Error()
	return r
}

type snapshotDoer struct {
	listingURL string
	body       []byte
	next       webfeed.Doer
}

func (d snapshotDoer) Do(req *http.Request) (*http.Response, error) {
	if req.URL.String() != d.listingURL {
		return d.next.Do(req)
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"text/html; charset=utf-8"}},
		Body:       io.NopCloser(bytes.NewReader(d.body)),
		Request:    req,
	}, nil
}

type countingDoer struct {
	next     webfeed.Doer
	requests atomic.Int64
	bytes    atomic.Int64
}

func (c *countingDoer) Do(req *http.Request) (*http.Response, error) {
	c.requests.Add(1)
	resp, err := c.next.Do(req)
	if err != nil {
		return nil, err
	}
	resp.Body = countingBody{ReadCloser: resp.Body, n: &c.bytes}
	return resp, nil
}

type countingBody struct {
	io.ReadCloser
	n *atomic.Int64
}

func (b countingBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.n.Add(int64(n))
	return n, err
}

func explain(s site, res *webfeed.Result) {
	rec := res.Recipe.Setup
	slog.Info("setup", "id", s.ID, "blocked", res.Blocked, "reasons", res.Reasons, "stages", rec.Stages,
		"confidence", rec.Confidence, "margin", rec.Margin, "judge_wanted", rec.JudgeWanted, "judge_reasons", rec.JudgeReasons)
	for i, c := range res.Candidates {
		var sample []string
		for _, e := range c.Entries[:min(3, len(c.Entries))] {
			sample = append(sample, e.Title)
		}
		slog.Info("candidate", "id", s.ID, "i", i, "score", fmt.Sprintf("%.2f", c.Score), "template", c.Template, "n", len(c.Entries),
			"dated", c.DateFrac, "nav", c.InNav, "hint", c.ContainerHint, "sample", strings.Join(sample, " / "))
	}
}

func formatDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func feedItems(ctx context.Context, client webfeed.Doer, feedURL string) ([]item, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", safehttp.UserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("feed returned HTTP %d", resp.StatusCode)
	}
	feed, err := gofeed.NewParser().Parse(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return nil, err
	}
	base, _ := url.Parse(feedURL)
	var items []item
	for _, fi := range feed.Items {
		link := strings.TrimSpace(fi.Link)
		if link == "" {
			continue
		}
		if base != nil {
			if u, err := base.Parse(link); err == nil {
				link = u.String()
			}
		}
		var d time.Time
		switch {
		case fi.PublishedParsed != nil:
			d = *fi.PublishedParsed
		case fi.UpdatedParsed != nil:
			d = *fi.UpdatedParsed
		}
		items = append(items, item{URL: link, Title: strings.TrimSpace(fi.Title), Date: formatDate(d)})
	}
	return items, nil
}
