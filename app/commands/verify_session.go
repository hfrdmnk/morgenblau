package commands

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/db"
)

type VerifyVisit struct {
	data string
	out  string
	only string
	anon bool
}

func (*VerifyVisit) Name() string { return "verify:visit" }
func (*VerifyVisit) Description() string {
	return "Visit the instance as the run account (or --anon) the way Inertia does; prints the page object or the raw body, status on stderr"
}

func (v *VerifyVisit) Flags(flags *flag.FlagSet) {
	flags.StringVar(&v.data, "data", "", "JSON `body` for a write")
	flags.StringVar(&v.out, "out", "", "Keep the body as NAME.json and the status as NAME.status in the evidence dir")
	flags.BoolVar(&v.anon, "anon", false, "Visit without the run's session")
	flags.StringVar(&v.only, "only", "", "Also load these comma-separated `props` with a partial reload, as router.reload({ only }) does")
}

func (*VerifyVisit) Arguments() []laravel.Argument {
	return []laravel.Argument{
		slugArgument(),
		{Name: "METHOD", Description: "GET, POST, PUT, PATCH or DELETE", Required: true},
		{Name: "PATH", Description: "A path on the instance, such as /sources", Required: true},
	}
}

var visitMethods = []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}

func (v *VerifyVisit) Run(ctx context.Context, c *console.Console) error {
	method, path := strings.ToUpper(c.Args[1]), c.Args[2]
	if !slices.Contains(visitMethods, method) {
		return fmt.Errorf("method %s is not one of %s", c.Args[1], strings.Join(visitMethods, ", "))
	}
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return errors.New("path must start with / and stay on the instance")
	}
	if err := checkOutName(v.out); err != nil {
		return err
	}
	var only []string
	if v.only != "" {
		if method != http.MethodGet {
			return errors.New("--only reloads a page, so it needs GET")
		}
		only = strings.Split(v.only, ",")
	}
	var data []byte
	if v.data != "" {
		if !jsontext.Value(v.data).IsValid() {
			return errors.New("--data must be JSON")
		}
		data = []byte(v.data)
	}
	_, state, err := findRun(ctx, c.Args[0])
	if err != nil {
		return err
	}
	if state.Status != "up" {
		return errRunDown
	}
	jarPath := ""
	if !v.anon {
		if err := requireIntactPDS(state); err != nil {
			return err
		}
		jarPath = state.runFile("cookies.json")
	}
	jar, err := openJar(jarPath)
	if err != nil {
		return err
	}
	lastPage := state.LastPage
	if lastPage == "" || v.anon {
		lastPage = "/"
	}
	result, err := visit(ctx, jar, state.BaseURL, lastPage, method, path, data, only)
	if err != nil {
		return err
	}
	if err := jar.save(); err != nil {
		return err
	}
	if result.page != "" && method == http.MethodGet && !v.anon {
		state.LastPage = result.page
		if err := state.save(); err != nil {
			return err
		}
	}
	body := result.body
	if pretty, err := indentJSON(body); err == nil {
		body = pretty
	}
	if v.out != "" {
		if err := os.WriteFile(filepath.Join(state.Dir, v.out+".json"), body, 0o600); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(state.Dir, v.out+".status"), fmt.Appendf(nil, "%d\n", result.status), 0o600); err != nil {
			return err
		}
	}
	_, _ = c.Stdout().Write(append(body, '\n'))
	for _, hop := range result.redirect {
		say(c, "redirect: %s", hop)
	}
	say(c, "status: %d", result.status)
	return nil
}

func indentJSON(body []byte) ([]byte, error) {
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		return nil, err
	}
	return marshalIndent(value)
}

type VerifyLogin struct{}

func (*VerifyLogin) Name() string { return "verify:login" }
func (*VerifyLogin) Description() string {
	return "Sign the run's cookie jar in as the run account through the dev login and wait for the login sync"
}

func (*VerifyLogin) Arguments() []laravel.Argument {
	return []laravel.Argument{slugArgument()}
}

func (*VerifyLogin) Run(ctx context.Context, c *console.Console) error {
	_, state, err := findRun(ctx, c.Args[0])
	if err != nil {
		return err
	}
	if err := requireAccount(state); err != nil {
		return err
	}
	if err := requireIntactPDS(state); err != nil {
		return err
	}
	jar, err := openJar(state.runFile("cookies.json"))
	if err != nil {
		return err
	}
	answer, err := jar.send(ctx, http.MethodPost, state.BaseURL+"/__dev/login", http.Header{}, nil)
	if err != nil {
		return err
	}
	if answer.status != http.StatusNoContent {
		return fmt.Errorf("POST /__dev/login returned %d: %s; see %s/server.log and %s/pds.log", answer.status, strings.TrimSpace(string(answer.body)), state.Dir, state.Dir)
	}
	if err := jar.save(); err != nil {
		return err
	}
	return finishLogin(ctx, c, state, "")
}

func finishLogin(ctx context.Context, c *console.Console, state *runState, via string) error {
	if _, err := waitForWork(ctx, state, 120*time.Second); err != nil {
		return err
	}
	state.LoggedIn = true
	if err := state.save(); err != nil {
		return err
	}
	out := map[string]any{"logged_in": true, "handle": state.PDS.Handle, "did": state.PDS.DID}
	if via != "" {
		out["via"] = via
	}
	return printJSON(c.Stdout(), out)
}

type VerifyWait struct {
	timeout int
}

func (*VerifyWait) Name() string { return "verify:wait" }
func (*VerifyWait) Description() string {
	return "Wait until the run has no pending or running sync_runs and no queued job that is due"
}

func (w *VerifyWait) Flags(flags *flag.FlagSet) {
	flags.IntVar(&w.timeout, "timeout", 120, "Give up after this many `seconds`")
}

func (*VerifyWait) Arguments() []laravel.Argument {
	return []laravel.Argument{slugArgument()}
}

func (w *VerifyWait) Run(ctx context.Context, c *console.Console) error {
	_, state, err := findRun(ctx, c.Args[0])
	if err != nil {
		return err
	}
	work, err := waitForWork(ctx, state, time.Duration(w.timeout)*time.Second)
	if err != nil {
		return err
	}
	return printJSON(c.Stdout(), work)
}

type pendingWork struct {
	ActiveSyncRuns int `json:"active_sync_runs" db:"active_sync_runs"`
	DueJobs        int `json:"due_jobs" db:"due_jobs"`
	FailedJobs     int `json:"failed_jobs" db:"failed_jobs"`
}

func waitForWork(ctx context.Context, state *runState, limit time.Duration) (pendingWork, error) {
	if state.Status != "up" {
		return pendingWork{}, errRunDown
	}
	conn, err := openDatabase(ctx, state.Database)
	if err != nil {
		return pendingWork{}, err
	}
	defer conn.Close()
	ctx = conn.Context(ctx)
	deadline := time.Now().Add(limit)
	for {
		work, err := db.SelectOne[pendingWork](ctx, `select
			(select count(*) from sync_runs where status in ('pending', 'running') and updated_at >= now() - interval '10 minutes') as active_sync_runs,
			(select count(*) from jobs where available_at <= now()) as due_jobs,
			(select count(*) from failed_jobs) as failed_jobs`)
		if err != nil {
			return pendingWork{}, err
		}
		if work.ActiveSyncRuns == 0 && work.DueJobs == 0 {
			return work, nil
		}
		if time.Now().After(deadline) {
			return work, fmt.Errorf("%d sync runs still active and %d jobs still due after %s; see %s/worker.log", work.ActiveSyncRuns, work.DueJobs, limit, state.Dir)
		}
		select {
		case <-ctx.Done():
			return work, ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

type VerifyOAuth struct{}

func (*VerifyOAuth) Name() string { return "verify:oauth" }
func (*VerifyOAuth) Description() string {
	return "Sign the run's cookie jar in through real OAuth on the run's PDS, then wait like verify:login"
}

func (*VerifyOAuth) Arguments() []laravel.Argument {
	return []laravel.Argument{slugArgument()}
}

func (*VerifyOAuth) Run(ctx context.Context, c *console.Console) error {
	_, state, err := findRun(ctx, c.Args[0])
	if err != nil {
		return err
	}
	if err := requireAccount(state); err != nil {
		return err
	}
	if err := requireIntactPDS(state); err != nil {
		return err
	}
	acct, err := readAccount(state)
	if err != nil {
		return err
	}
	jar, err := openJar(state.runFile("cookies.json"))
	if err != nil {
		return err
	}
	if err := oauthSignIn(ctx, state, jar, acct); err != nil {
		return err
	}
	if err := jar.save(); err != nil {
		return err
	}
	return finishLogin(ctx, c, state, "oauth")
}

func oauthSignIn(ctx context.Context, state *runState, jar *cookieJar, acct runAccount) error {
	base, iss := state.BaseURL, state.PDS.URL
	form := url.Values{"handle": {acct.Handle}}.Encode()
	login, err := jar.sendOnce(ctx, http.MethodPost, base+"/oauth/login", http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}, []byte(form))
	if err != nil {
		return err
	}
	authorize := login.header.Get("Location")
	if !strings.HasPrefix(authorize, iss+"/oauth/authorize?") {
		return fmt.Errorf("POST /oauth/login did not redirect to %s/oauth/authorize (status %d, location %q); see %s/server.log", iss, login.status, authorize, state.Dir)
	}
	as, err := openJar("")
	if err != nil {
		return err
	}
	page, err := as.sendOnce(ctx, http.MethodGet, authorize, http.Header{
		"Sec-Fetch-Site": {"cross-site"}, "Sec-Fetch-Mode": {"navigate"}, "Sec-Fetch-Dest": {"document"},
	}, nil)
	if err != nil || page.status != http.StatusOK {
		return fmt.Errorf("the authorize page did not load: %v", statusOr(page, err))
	}
	csrf := as.cookies["csrf-token"]
	if csrf == "" {
		return errors.New("the authorize page set no csrf-token cookie")
	}
	asAPI := func(endpoint string, body any) (reply, error) {
		encoded, err := json.Marshal(body)
		if err != nil {
			return reply{}, err
		}
		return as.sendOnce(ctx, http.MethodPost, iss+"/@atproto/oauth-provider/~api/"+endpoint, http.Header{
			"Content-Type": {"application/json"}, "Sec-Fetch-Site": {"same-origin"}, "Sec-Fetch-Mode": {"same-origin"},
			"Sec-Fetch-Dest": {"empty"}, "Origin": {iss}, "Referer": {authorize}, "X-Csrf-Token": {csrf},
		}, encoded)
	}
	signIn, err := asAPI("sign-in", map[string]any{"locale": "en", "identifier": acct.Handle, "password": acct.Password, "remember": true})
	if err != nil || signIn.status != http.StatusOK {
		return fmt.Errorf("AS sign-in failed: %v", providerError(signIn, err))
	}
	consent, err := asAPI("consent", map[string]string{"did": acct.DID})
	if err != nil || consent.status != http.StatusOK {
		return fmt.Errorf("AS consent failed: %v", providerError(consent, err))
	}
	var next struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(consent.body, &next); err != nil || next.URL == "" {
		return errors.New("AS consent named no next URL")
	}
	finish, err := as.sendOnce(ctx, http.MethodGet, next.URL, http.Header{
		"Sec-Fetch-Site": {"same-origin"}, "Sec-Fetch-Mode": {"navigate"}, "Sec-Fetch-Dest": {"document"}, "Referer": {authorize},
	}, nil)
	if err != nil {
		return err
	}
	callback := finish.header.Get("Location")
	if !strings.HasPrefix(callback, base+"/oauth/callback?") {
		before, _, _ := strings.Cut(callback, "?")
		return fmt.Errorf("the AS sent the browser to '%s', not %s/oauth/callback", before, base)
	}
	result, err := jar.sendOnce(ctx, http.MethodGet, callback, http.Header{}, nil)
	if err != nil {
		return err
	}
	if location := result.header.Get("Location"); result.status != http.StatusFound || (location != "/" && location != base && location != base+"/") {
		return fmt.Errorf("GET /oauth/callback answered %d %q: %s; see %s/server.log", result.status, location, strings.TrimSpace(string(result.body)), state.Dir)
	}
	return nil
}

func (j *cookieJar) sendOnce(ctx context.Context, method, target string, header http.Header, body []byte) (reply, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, strings.NewReader(string(body)))
	if err != nil {
		return reply{}, err
	}
	req.Header = header.Clone()
	j.attach(req)
	res, err := noRedirects.Do(req)
	if err != nil {
		return reply{}, err
	}
	defer res.Body.Close()
	content, err := io.ReadAll(res.Body)
	if err != nil {
		return reply{}, err
	}
	j.keep(res)
	return reply{status: res.StatusCode, header: res.Header, body: content, url: target, request: req}, nil
}

func statusOr(r reply, err error) any {
	if err != nil {
		return err
	}
	return r.status
}

func providerError(r reply, err error) any {
	if err != nil {
		return err
	}
	var failure struct {
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	_ = json.Unmarshal(r.body, &failure)
	return fmt.Sprintf("%d %s %s", r.status, failure.Error, failure.Description)
}
