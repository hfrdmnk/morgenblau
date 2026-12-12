package services

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/bluesky-social/indigo/atproto/auth/oauth"
	"github.com/bluesky-social/indigo/atproto/identity"
	"github.com/bluesky-social/indigo/atproto/syntax"
	lru "github.com/hashicorp/golang-lru/v2"
	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/access"
	"app/atidentity"
	"app/atsession"
	"app/atxrpc"
	"app/claude"
	"app/feedfinder"
	"app/fetcher"
	"app/localnet"
	"app/newsletters"
	oauthconfig "app/oauth/config"
	"app/oauth/grants"
	"app/oauth/localflow"
	"app/oauth/store"
	"app/profiles"
	"app/safehttp"
	"app/standardfeed"
	"app/websource"
)

type SignIn interface {
	StartAuthFlow(ctx context.Context, identifier string) (string, error)
	ProcessCallback(ctx context.Context, params url.Values) (*oauth.ClientSessionData, error)
	Logout(ctx context.Context, did syntax.DID, sessionID string) error
}

type ImportGrants interface {
	Start(ctx context.Context, did syntax.DID, scope string) (authorize, state string, err error)
	Finish(ctx context.Context, params url.Values) (*atsession.Session, func(context.Context), error)
}

type FeedFinder interface {
	Resolve(ctx context.Context, url string) ([]feedfinder.Candidate, error)
}

type FeedFetcher interface {
	Fetch(ctx context.Context, rawURL string, state fetcher.FeedState) (*fetcher.Result, error)
}

type Publications interface {
	GetPublication(ctx context.Context, rawURI string) (*standardfeed.Publication, error)
	ListDocuments(ctx context.Context, pubURI string) ([]standardfeed.Document, error)
}

type Services struct {
	SafeClient     *http.Client
	XRPCCooldown   *atxrpc.HostCooldown
	Identity       identity.Directory
	LocalNetwork   *localnet.Network
	OAuthClient    *oauthconfig.Config
	OAuthErr       error
	SignIn         SignIn
	ImportGrants   ImportGrants
	SessionStore   store.Store
	Sessions       *atsession.Manager
	Profiles       *profiles.Cache
	Admins         access.Admins
	Allowlist      access.Allowlist
	FeedbackTo     string
	OriginSecret   string
	Fetcher        *fetcher.Fetcher
	UndatedHistory func(feedURL string) bool
	WebSources     *websource.Service
	FeedFinder     FeedFinder
	FeedFetcher    FeedFetcher
	Publications   Publications
	Newsletters    newsletters.Config
	Claude         claude.Config
	EntryPreviews  *lru.Cache[string, []byte]
	PreviewDecodes chan struct{}
}

const (
	entryPreviewCapacity = 256
	maxPreviewDecodes    = 2
)

func New(env *config.Env, app *laravel.App) Services {
	localNetwork, err := localnet.Load(env)
	if err != nil {
		slog.Error("local PLC and PDS disabled", "err", err)
		localNetwork = nil
	}
	safeClient := safehttp.NewClient(30*time.Second, 5, localNetwork.SafeHTTPOptions()...)
	cooldown := &atxrpc.HostCooldown{}
	directory := atidentity.Guarded(safeClient)
	if localNetwork != nil {
		directory = atidentity.Local(safeClient, localNetwork.PLC, localNetwork.PDS, cooldown)
	}

	oauthClient, oauthErr := oauthconfig.Load(oauthEnv(env), app.Config().Server.Port)
	var oauthApp atsession.OAuthApp = unconfigured{fmt.Errorf("OAuth sign-in is not configured: %w", oauthErr)}
	var signIn SignIn = unconfigured{fmt.Errorf("OAuth sign-in is not configured: %w", oauthErr)}
	var importGrants ImportGrants = unconfigured{fmt.Errorf("OAuth sign-in is not configured: %w", oauthErr)}
	if oauthErr == nil {
		clientApp := NewOAuthApp(oauthClient.Indigo, safeClient, directory)
		oauthApp, signIn = clientApp, clientApp
		grantFlow := grants.Flow{App: clientApp, Client: oauthClient.Imports}
		if localNetwork != nil {
			signIn = localflow.App{ClientApp: clientApp, PDS: localNetwork.PDS}
			grantFlow.LocalPDS = localNetwork.PDS
		}
		importGrants = grantFlow
	}

	claudeConfig := claude.Config{APIKey: env.String("ANTHROPIC_API_KEY", "")}
	web := webSources(env, safeClient, app.Config().Server.Port, claudeConfig)
	feeds := fetcher.New(append(localNetwork.FeedFetchOptions(), fetcher.WithLocalFeeds(func(u *url.URL) bool { return web.IsFeedURL(u.String()) }, web.FeedHandler()))...)
	publications := standardfeed.NewClient(directory, safeClient, cooldown)

	return Services{
		SafeClient:     safeClient,
		XRPCCooldown:   cooldown,
		Identity:       directory,
		LocalNetwork:   localNetwork,
		OAuthClient:    oauthClient,
		OAuthErr:       oauthErr,
		SignIn:         signIn,
		ImportGrants:   importGrants,
		Sessions:       atsession.NewManager(oauthApp, devConfig(env, localNetwork), safeClient, store.Store{}, cooldown),
		Profiles:       profiles.New(directory, profiles.PDSFetcher{Client: safeClient, Cooldown: cooldown}),
		Admins:         env.Value("ADMIN_DIDS", access.Admins(nil), didList(access.ParseAdmins)),
		Allowlist:      allowlist(env),
		FeedbackTo:     env.String("FEEDBACK_EMAIL", ""),
		OriginSecret:   env.String("CLOUDFLARE_ORIGIN_SECRET", ""),
		Fetcher:        feeds,
		UndatedHistory: web.IsFeedURL,
		WebSources:     web,
		FeedFinder:     feedfinder.New(safeClient).WithStandardResolver(publications),
		FeedFetcher:    feeds,
		Publications:   publications,
		Newsletters:    newsletterConfig(env, app.Config().App.Env),
		Claude:         claudeConfig,
		EntryPreviews:  imageCache(entryPreviewCapacity),
		PreviewDecodes: make(chan struct{}, maxPreviewDecodes),
	}
}

func imageCache(capacity int) *lru.Cache[string, []byte] {
	cache, _ := lru.New[string, []byte](capacity)
	return cache
}

func (s *Services) NewsletterConfig() newsletters.Config {
	return s.Newsletters
}

func newsletterConfig(env *config.Env, appEnv config.Environment) newsletters.Config {
	cfg := newsletters.Config{
		WebhookSecret:   env.String("POSTSHIBA_WEBHOOK_SECRET", ""),
		MaxMessageBytes: env.Value("NEWSLETTER_MAX_MESSAGE_BYTES", newsletters.DefaultMaxMessageBytes, positiveBytes),
	}
	if cfg.WebhookSecret == "" && appEnv == config.Local {
		cfg.WebhookSecret = newsletters.LocalWebhookSecret
	}
	cfg.Domain = env.String("NEWSLETTER_DOMAIN", "")
	if cfg.Domain == "" && env.String("POSTSHIBA_WEBHOOK_SECRET", "") != "" {
		cfg.Domain = env.Require("NEWSLETTER_DOMAIN")
	}
	return cfg
}

func positiveBytes(raw string) (int64, error) {
	n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || n <= 0 {
		return 0, errors.New("isn't a positive number of bytes")
	}
	return n, nil
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}

func NewOAuthApp(cfg *oauth.ClientConfig, client *http.Client, directory identity.Directory) *oauth.ClientApp {
	app := oauth.NewClientApp(cfg, store.Store{})
	app.Client = client
	app.Dir = directory
	return app
}

func oauthEnv(env *config.Env) map[string]string {
	vars := map[string]string{}
	for _, name := range []string{
		"BLUESKY_OAUTH_PRIVATE_KEY",
		"BLUESKY_OAUTH_SCOPE",
		"BLUESKY_OAUTH_CLIENT_NAME",
		"BLUESKY_OAUTH_CLIENT_URI",
		"BLUESKY_CLIENT_ID",
		"BLUESKY_REDIRECT",
	} {
		vars[name] = env.String(name, "")
	}
	return vars
}

func devConfig(env *config.Env, localNetwork *localnet.Network) *atsession.DevConfig {
	dev, err := atsession.LoadDevConfig(env)
	if err == nil {
		err = localNetwork.CheckDevPDS(dev)
	}
	if err != nil {
		slog.Error("development login disabled", "err", err)
		return nil
	}
	return dev
}

func allowlist(env *config.Env) access.Allowlist {
	if !env.Bool("ALPHA_ENABLED", false) {
		return nil
	}
	if env.Require("ALPHA_ALLOWED_DIDS") == "" {
		return access.Allowlist{}
	}
	return env.Value("ALPHA_ALLOWED_DIDS", access.Allowlist{}, didList(access.ParseAllowlist))
}

func webSources(env *config.Env, client *http.Client, port int, claudeConfig claude.Config) *websource.Service {
	cfg := websource.Config{
		GenerationsPerHour: websource.GenerationsPerReaderHour,
		ModelDailyUSD:      websource.ModelDailyUSD(env),
		PollInterval:       websource.PollInterval(env),
	}
	base, err := websource.PublicBaseURL(env, port)
	cfg.PublicBaseURL = base
	var gen websource.Generator
	if err == nil {
		var model bool
		gen, model, err = websource.NewGenerator(client, claudeConfig)
		slog.Info("feed generation", "model", model)
	}
	if err != nil {
		slog.Error("feed generation disabled", "err", err)
		gen = nil
	}
	return websource.NewService(gen, cfg)
}

func didList[T any](parse func(string) (T, error)) func(string) (T, error) {
	return func(raw string) (T, error) {
		list, err := parse(raw)
		if err != nil {
			var zero T
			return zero, errors.New("isn't a comma-separated list of DIDs")
		}
		return list, nil
	}
}

type unconfigured struct{ err error }

func (u unconfigured) StartAuthFlow(context.Context, string) (string, error) {
	return "", u.err
}

func (u unconfigured) ProcessCallback(context.Context, url.Values) (*oauth.ClientSessionData, error) {
	return nil, u.err
}

func (u unconfigured) ResumeSession(context.Context, syntax.DID, string) (*oauth.ClientSession, error) {
	return nil, u.err
}

func (u unconfigured) Logout(context.Context, syntax.DID, string) error {
	return u.err
}

func (u unconfigured) Start(context.Context, syntax.DID, string) (string, string, error) {
	return "", "", u.err
}

func (u unconfigured) Finish(context.Context, url.Values) (*atsession.Session, func(context.Context), error) {
	return nil, nil, u.err
}
