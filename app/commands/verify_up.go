package commands

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/process"
)

type VerifyUp struct {
	admin bool
}

func (*VerifyUp) Name() string { return "verify:up" }
func (*VerifyUp) Description() string {
	return "Start an isolated instance: own Postgres database, server, queue worker, PDS, account and fixture feeds; prints its state"
}

func (u *VerifyUp) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&u.admin, "admin", false, "List the run account in ADMIN_DIDS so it can open /admin")
}

func (*VerifyUp) Arguments() []laravel.Argument {
	return []laravel.Argument{slugArgument()}
}

type runSecrets struct {
	AppKey        string
	OAuthKey      string
	WebhookSecret string
	AppPassword   string
	Admins        string
}

type runAccount struct {
	Handle      string `json:"handle"`
	DID         string `json:"did"`
	Password    string `json:"password"`
	AppPassword string `json:"app_password"`
}

func readAccount(state *runState) (runAccount, error) {
	var acct runAccount
	raw, err := os.ReadFile(state.runFile("account.json"))
	if err != nil {
		return acct, err
	}
	return acct, json.Unmarshal(raw, &acct)
}

func (u *VerifyUp) Run(ctx context.Context, c *console.Console) error {
	slug := c.Args[0]
	if err := checkSlug(slug); err != nil {
		return err
	}
	ck, err := checkoutOf(ctx)
	if err != nil {
		return err
	}
	dev := nodeMajor(ctx) >= nodeMajorMin && toolsInstalled(ck) == nil
	if u.admin && !dev {
		return errors.New("--admin needs the run's own account, which needs the local PDS")
	}
	scope, err := runScope(ck, dev)
	if err != nil {
		return err
	}
	state, err := reserve(ck, slug, dev)
	if err != nil {
		return err
	}
	if err := u.start(ctx, c, ck, state, scope); err != nil {
		say(c, "up did not finish; stopping what it started")
		if downErr := downRun(context.WithoutCancel(ctx), c, ck, state, false); downErr != nil {
			say(c, "%v", downErr)
		}
		return err
	}
	return printJSON(c.Stdout(), state)
}

func reserve(ck checkout, slug string, dev bool) (*runState, error) {
	dir := filepath.Join(ck.runs, time.Now().Format("2006-01-02")+"-"+slug)
	if err := os.MkdirAll(filepath.Join(dir, "run"), 0o700); err != nil {
		return nil, err
	}
	unlock, err := lockPorts(ck)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if existing, err := loadState(dir); err == nil && (existing.Status == "up" || existing.Status == "starting") {
		return nil, fmt.Errorf("run '%s' is already up at %s; run: laravel verify:down %s", slug, existing.BaseURL, slug)
	}
	claimed := claimedPorts(ck)
	ports := runPorts{HTTP: freePort(8300, claimed)}
	if dev {
		ports.PLC = freePort(2900, claimed)
		ports.PDS = freePort(2900, claimed)
		ports.Fixtures = freePort(2950, claimed)
		ports.Decoy = freePort(2950, claimed)
	}
	state := newState(slug, dir, ports, dev, time.Now())
	state.StartupPid, state.StartupStart = os.Getpid(), pidStart(os.Getpid())
	return &state, state.save()
}

func (u *VerifyUp) start(ctx context.Context, c *console.Console, ck checkout, state *runState, scope string) error {
	if state.PDS != nil {
		say(c, "starting the PDS and the fixture feed server")
		if err := startPDS(ctx, ck, state); err != nil {
			return err
		}
		if err := startProcess(ctx, state, "fixtures", ck.tools, []envVar{
			{"FIXTURE_PORT", portOf(state.Fixtures.URL)}, {"DECOY_PORT", portOf(state.Fixtures.DecoyURL)},
		}, "node", "feed-fixtures.mjs"); err != nil {
			return err
		}
	}
	say(c, "building %s", state.runFile("morgenblau"))
	if res, err := process.Dir(ck.app).Timeout(15*time.Minute).Run(ctx, "go", "build", "-o", state.runFile("morgenblau"), "."); err != nil || res.ExitCode != 0 {
		_ = os.WriteFile(state.runFile("build.log"), []byte(resultText(res)), 0o600)
		return fmt.Errorf("go build failed; see %s", state.runFile("build.log"))
	}
	basePath, err := prepareBasePath(ck, state)
	if err != nil {
		return err
	}
	dbURL, err := runDatabaseURL(ctx, state)
	if err != nil {
		return err
	}
	say(c, "creating database %s", state.Database)
	if err := db.CreateDatabase(ctx, db.Config{URL: dbURL}, postgres.Driver); err != nil {
		return fmt.Errorf("create the run database: %w", err)
	}
	secrets := runSecrets{
		AppKey:        crypt.GenerateKey(crypt.AES256CBC),
		WebhookSecret: randomHex(32),
	}
	secrets.OAuthKey, err = oauthPrivateKey()
	if err != nil {
		return err
	}
	if err := writePrivateJSON(state.runFile("secrets.json"), map[string]string{"webhook_secret": secrets.WebhookSecret}); err != nil {
		return err
	}
	env := serverEnv(state, secrets, basePath, dbURL, scope)
	if res, err := runBinary(state, env).Timeout(5*time.Minute).Run(ctx, state.runFile("morgenblau"), "migrate", "--force"); err != nil || res.ExitCode != 0 {
		_ = os.WriteFile(state.runFile("migrate.log"), []byte(resultText(res)), 0o600)
		return fmt.Errorf("migrations failed; see %s", state.runFile("migrate.log"))
	}
	if state.PDS != nil {
		if err := waitFor(ctx, state, "pds", 60*time.Second, state.PDS.URL+"/xrpc/com.atproto.server.describeServer"); err != nil {
			return fmt.Errorf("the local PDS did not start; see %s/pds.log", state.Dir)
		}
		if err := waitFor(ctx, state, "fixtures", 10*time.Second, state.Fixtures.URL+"/"); err != nil {
			return fmt.Errorf("the fixture feed server did not start; see %s/fixtures.log", state.Dir)
		}
		acct, err := createAccount(ctx, state.PDS.URL, runHandle(state.Slug))
		if err != nil {
			return fmt.Errorf("could not create the run's account on %s: %w", state.PDS.URL, err)
		}
		if err := writePrivateJSON(state.runFile("account.json"), acct); err != nil {
			return err
		}
		state.PDS.Handle, state.PDS.DID = acct.Handle, acct.DID
		secrets.AppPassword = acct.AppPassword
		if u.admin {
			secrets.Admins = acct.DID
		}
		if err := state.save(); err != nil {
			return err
		}
		env = serverEnv(state, secrets, basePath, dbURL, scope)
	}
	say(c, "starting the server and the queue worker")
	if err := startProcess(ctx, state, "server", state.runDir(), env, state.runFile("morgenblau"), "serve"); err != nil {
		return err
	}
	if err := startProcess(ctx, state, "worker", state.runDir(), env, state.runFile("morgenblau"), "queue:work"); err != nil {
		return err
	}
	if err := waitFor(ctx, state, "server", 60*time.Second, state.BaseURL+"/up"); err != nil {
		return fmt.Errorf("instance not healthy after 60s; see %s/server.log", state.Dir)
	}
	if processStatus(ctx, state, "worker") != "yes" {
		return fmt.Errorf("the queue worker is not running; see %s/worker.log", state.Dir)
	}
	state.Status, state.StartupPid, state.StartupStart = "up", 0, ""
	return state.save()
}

func runBinary(state *runState, env []envVar) *process.Runner {
	runner := process.Dir(state.runDir()).WithoutInheritingEnv().Env("PATH", os.Getenv("PATH")).Env("HOME", os.Getenv("HOME"))
	for _, v := range env {
		runner = runner.Env(v.name, v.value)
	}
	return runner
}

func portOf(origin string) string {
	return origin[strings.LastIndex(origin, ":")+1:]
}

func startPDS(ctx context.Context, ck checkout, state *runState) error {
	data := state.runFile("pds")
	if err := os.MkdirAll(data, 0o700); err != nil {
		return err
	}
	return startProcess(ctx, state, "pds", ck.tools, []envVar{
		{"PDS_DATA_DIR", data},
		{"PDS_PORT", portOf(state.PDS.URL)},
		{"PLC_PORT", portOf(state.PDS.PLCURL)},
		{"PDS_ADMIN_PASSWORD", randomHex(32)},
		{"PDS_JWT_SECRET", randomHex(32)},
	}, "node", "boot.mjs")
}

func prepareBasePath(ck checkout, state *runState) (string, error) {
	base := state.runFile("base")
	public := filepath.Join(base, "public")
	for _, dir := range []string{public, filepath.Join(base, "storage", "app", "private"), filepath.Join(base, "storage", "app", "public")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
	}
	entries, err := os.ReadDir(filepath.Join(ck.app, "public"))
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if entry.Name() == "hot" {
			continue
		}
		link := filepath.Join(public, entry.Name())
		_ = os.Remove(link)
		if err := os.Symlink(filepath.Join(ck.app, "public", entry.Name()), link); err != nil {
			return "", err
		}
	}
	return base, nil
}

func serverEnv(state *runState, secrets runSecrets, basePath, dbURL, scope string) []envVar {
	dev := state.PDS != nil
	env := []envVar{
		{"APP_ENV", "local"},
		{"APP_DEBUG", "true"},
		{"APP_KEY", secrets.AppKey},
		{"APP_URL", state.BaseURL},
		{"APP_BASE_PATH", basePath},
		{"SERVER_HOST", "127.0.0.1"},
		{"SERVER_PORT", strconv.Itoa(state.HTTPPort)},
		{"DATABASE_URL", dbURL},
		{"DB_CONNECTION", ""},
		{"DB_READ_HOSTS", ""},
		{"DB_WRITE_URL", ""},
		{"SESSION_DRIVER", "database"},
		{"CACHE_STORE", "database"},
		{"QUEUE_CONNECTION", "database"},
		{"LOG_CHANNEL", "stderr"},
		{"LOG_LEVEL", "info"},
		{"MAIL_MAILER", "log"},
		{"BROADCAST_CONNECTION", "log"},
		{"INERTIA_SSR", "false"},
		{"OTEL_SDK_DISABLED", "true"},
		{"LARAVEL_CLOUD", ""},
		{"CLOUDFLARE_ORIGIN_SECRET", ""},
		{"FEEDBACK_EMAIL", ""},
		{"PUBLIC_BASE_URL", ""},
		{"ALPHA_ENABLED", "false"},
		{"ALPHA_ALLOWED_DIDS", ""},
		{"ADMIN_DIDS", secrets.Admins},
		{"DEV_LOGIN_ENABLED", strconv.FormatBool(dev)},
		{"ATPROTO_HANDLE", ""},
		{"ATPROTO_PASSWORD", secrets.AppPassword},
		{"ATPROTO_PDS", ""},
		{"PLC_URL", ""},
		{"FEED_FIXTURE_ORIGIN", ""},
		{"BLUESKY_OAUTH_PRIVATE_KEY", secrets.OAuthKey},
		{"BLUESKY_OAUTH_SCOPE", scope},
		{"BLUESKY_CLIENT_ID", ""},
		{"BLUESKY_REDIRECT", ""},
		{"BLUESKY_OAUTH_CLIENT_NAME", ""},
		{"BLUESKY_OAUTH_CLIENT_URI", ""},
		{"NEWSLETTER_DOMAIN", state.NewsletterDomain},
		{"POSTSHIBA_WEBHOOK_SECRET", secrets.WebhookSecret},
	}
	if dev {
		set(env, "ATPROTO_HANDLE", state.PDS.Handle)
		set(env, "ATPROTO_PDS", state.PDS.URL)
		set(env, "PLC_URL", state.PDS.PLCURL)
		set(env, "FEED_FIXTURE_ORIGIN", state.Fixtures.URL)
	}
	return env
}

func set(env []envVar, name, value string) {
	for i := range env {
		if env[i].name == name {
			env[i].value = value
		}
	}
}

func runDatabaseURL(ctx context.Context, state *runState) (string, error) {
	return databaseURL(ctx, state.Database)
}

func databaseURL(ctx context.Context, name string) (string, error) {
	u, err := url.Parse(config.From(ctx).Database.URL)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Host == "" {
		return "", errors.New("DATABASE_URL in app/.env must name the local Postgres server, such as postgres://postgres@127.0.0.1:5432/laravel")
	}
	u.Path = "/" + name
	return u.String(), nil
}

func openDatabase(ctx context.Context, name string) (*db.DB, error) {
	dsn, err := databaseURL(ctx, name)
	if err != nil {
		return nil, err
	}
	return db.Open(db.Config{URL: dsn, MaxConnections: 2}, postgres.Driver)
}

func dropDatabase(ctx context.Context, name string) error {
	server, err := openDatabase(ctx, "postgres")
	if err != nil {
		return err
	}
	defer server.Close()
	_, err = server.ExecContext(ctx, `drop database if exists "`+name+`" with (force)`)
	return err
}

func waitFor(ctx context.Context, state *runState, name string, limit time.Duration, target string) error {
	client := http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		if res, err := client.Get(target); err == nil {
			_ = res.Body.Close()
			if res.StatusCode < 300 {
				return nil
			}
		}
		if processStatus(ctx, state, name) != "yes" {
			return fmt.Errorf("%s is not running", name)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	return fmt.Errorf("%s did not answer within %s", name, limit)
}

func randomHex(bytes int) string {
	buf := make([]byte, bytes)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func oauthPrivateKey() (string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})), nil
}

func createAccount(ctx context.Context, pds, handle string) (runAccount, error) {
	password := randomHex(24)
	var created struct {
		Handle    string `json:"handle"`
		DID       string `json:"did"`
		AccessJwt string `json:"accessJwt"`
	}
	if err := postJSON(ctx, pds+"/xrpc/com.atproto.server.createAccount", "", map[string]string{
		"handle": handle, "email": "verify@example.com", "password": password,
	}, &created); err != nil {
		return runAccount{}, err
	}
	var app struct {
		Password string `json:"password"`
	}
	if err := postJSON(ctx, pds+"/xrpc/com.atproto.server.createAppPassword", created.AccessJwt, map[string]string{"name": "verify"}, &app); err != nil {
		return runAccount{}, err
	}
	return runAccount{Handle: created.Handle, DID: created.DID, Password: password, AppPassword: app.Password}, nil
}

func postJSON(ctx context.Context, target, bearer string, body, into any) error {
	encoded, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(encoded))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	res, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", target[strings.LastIndex(target, "/")+1:], res.Status)
	}
	return json.UnmarshalRead(res.Body, into)
}

func runScope(ck checkout, dev bool) (string, error) {
	scope := strings.TrimSpace(os.Getenv("BLUESKY_OAUTH_SCOPE"))
	if scope == "" {
		example, err := os.ReadFile(filepath.Join(ck.app, ".env.example"))
		if err != nil {
			return "", err
		}
		for line := range strings.Lines(string(example)) {
			if value, ok := strings.CutPrefix(strings.TrimSpace(line), "BLUESKY_OAUTH_SCOPE="); ok {
				scope = strings.Trim(value, `"`)
			}
		}
	}
	if !dev {
		return scope, nil
	}
	access, err := os.ReadFile(filepath.Join(ck.app, "lexicons", "blue", "morgen", "access.json"))
	if err != nil {
		return "", err
	}
	return localOAuthScope(scope, access)
}

func localOAuthScope(scope string, accessJSON []byte) (string, error) {
	var set struct {
		ID   string `json:"id"`
		Defs struct {
			Main struct {
				Permissions []struct {
					Resource   string         `json:"resource"`
					Action     jsontext.Value `json:"action"`
					Collection []string       `json:"collection"`
				} `json:"permissions"`
			} `json:"main"`
		} `json:"defs"`
	}
	if err := json.Unmarshal(accessJSON, &set); err != nil {
		return "", fmt.Errorf("read the permission set: %w", err)
	}
	var expanded []string
	for _, permission := range set.Defs.Main.Permissions {
		if permission.Resource != "repo" || permission.Action != nil {
			return "", fmt.Errorf("verify cannot expand a %s permission of %s", permission.Resource, set.ID)
		}
		for _, collection := range permission.Collection {
			expanded = append(expanded, "repo:"+collection)
		}
	}
	var out []string
	found := false
	for _, token := range strings.Fields(scope) {
		switch {
		case token == "include:"+set.ID:
			out = append(out, expanded...)
			found = true
		case strings.HasPrefix(token, "include:"):
			return "", fmt.Errorf("verify cannot expand %s from BLUESKY_OAUTH_SCOPE for the local PDS; only a bare include:%s has an expansion", token, set.ID)
		default:
			out = append(out, token)
		}
	}
	if !found {
		return "", fmt.Errorf("BLUESKY_OAUTH_SCOPE has no include:%s to expand", set.ID)
	}
	return strings.Join(out, " "), nil
}
