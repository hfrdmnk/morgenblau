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
	"app/claude"
	"app/feedfinder"
	"app/fetcher"
	"app/localnet"
	"app/newsletters"
	oauthconfig "app/oauth/config"
	"app/oauth/localflow"
	"app/oauth/store"
	"app/profiles"
	"app/safehttp"
	"app/standardfeed"
	"app/websource"
	"app/youtube"
)

type SignIn interface {
	StartAuthFlow(ctx context.Context, identifier string) (string, error)
	ProcessCallback(ctx context.Context, params url.Values) (*oauth.ClientSessionData, error)
	Logout(ctx context.Context, did syntax.DID, sessionID string) error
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

type Captions interface {
	Fetch(ctx context.Context, videoID string) (youtube.Transcript, error)
}

type Services struct {
	SafeClient     *http.Client
	Identity       identity.Directory
	LocalNetwork   *localnet.Network
	OAuthClient    *oauthconfig.Config
	OAuthErr       error
	SignIn         SignIn
	SessionStore   store.Store
	Sessions       *atsession.Manager
	Profiles       *profiles.Cache
	Admins         access.Admins
	Allowlist      access.Allowlist
	FeedbackTo     string
	Fetcher        *fetcher.Fetcher
	UndatedHistory func(feedURL string) bool
	WebSources     *websource.Service
	FeedFinder     FeedFinder
	FeedFetcher    FeedFetcher
	Publications   Publications
	Newsletters    newsletters.Config
	Captions       Captions
	Claude         claude.Config
	EntryPreviews  *lru.Cache[string, []byte]
	PreviewDecodes chan struct{}
	AvatarThumbs   *lru.Cache[string, []byte]
}

const (
	entryPreviewCapacity = 256
	maxPreviewDecodes    = 2
	avatarThumbCapacity  = 2048
)

func New(env *config.Env, app *laravel.App) Services {
	getenv := func(name string) string { return env.String(name, "") }

	localNetwork, err := localnet.Load(getenv)
	if err != nil {
		slog.Error("local PLC and PDS disabled", "err", err)
		localNetwork = nil
	}
	safeClient := safehttp.NewClient(30*time.Second, 5, localNetwork.SafeHTTPOptions()...)
	directory := atidentity.Guarded(safeClient)
	if localNetwork != nil {
		directory = atidentity.Local(safeClient, localNetwork.PLC, localNetwork.PDS)
	}

	oauthClient, oauthErr := oauthconfig.Load(oauthEnv(getenv), app.Config().Server.Port)
	var oauthApp atsession.OAuthApp = unconfigured{fmt.Errorf("OAuth sign-in is not configured: %w", oauthErr)}
	var signIn SignIn = unconfigured{fmt.Errorf("OAuth sign-in is not configured: %w", oauthErr)}
	if oauthErr == nil {
		clientApp := NewOAuthApp(oauthClient.Indigo, safeClient, directory)
		oauthApp, signIn = clientApp, clientApp
		if localNetwork != nil {
			signIn = localflow.App{ClientApp: clientApp, PDS: localNetwork.PDS}
		}
	}

	claudeConfig := claude.Config{APIKey: getenv("ANTHROPIC_API_KEY")}
	web := webSources(getenv, safeClient, app.Config().Server.Port, claudeConfig)
	feeds := fetcher.New(append(localNetwork.FeedFetchOptions(), fetcher.WithLocalFeeds(func(u *url.URL) bool { return web.IsFeedURL(u.String()) }, web.FeedHandler()))...)
	publications := standardfeed.NewClient(directory, safeClient)

	return Services{
		SafeClient:     safeClient,
		Identity:       directory,
		LocalNetwork:   localNetwork,
		OAuthClient:    oauthClient,
		OAuthErr:       oauthErr,
		SignIn:         signIn,
		Sessions:       atsession.NewManager(oauthApp, devConfig(getenv, localNetwork), safeClient, store.Store{}),
		Profiles:       profiles.New(directory, profiles.PDSFetcher{Client: safeClient}),
		Admins:         env.Value("ADMIN_DIDS", access.Admins(nil), didList(access.ParseAdmins)),
		Allowlist:      allowlist(env),
		FeedbackTo:     strings.TrimSpace(getenv("FEEDBACK_EMAIL")),
		Fetcher:        feeds,
		UndatedHistory: web.IsFeedURL,
		WebSources:     web,
		FeedFinder:     feedfinder.New(safeClient).WithStandardResolver(publications),
		FeedFetcher:    feeds,
		Publications:   publications,
		Newsletters:    newsletterConfig(env, app.Config().App.Env),
		Captions:       youtube.New(safeClient, localNetwork.YouTubeOrigin()),
		Claude:         claudeConfig,
		EntryPreviews:  imageCache(entryPreviewCapacity),
		PreviewDecodes: make(chan struct{}, maxPreviewDecodes),
		AvatarThumbs:   imageCache(avatarThumbCapacity),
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

func oauthEnv(getenv func(string) string) map[string]string {
	vars := map[string]string{}
	for _, name := range []string{
		"BLUESKY_OAUTH_PRIVATE_KEY",
		"BLUESKY_OAUTH_SCOPE",
		"BLUESKY_OAUTH_CLIENT_NAME",
		"BLUESKY_OAUTH_CLIENT_URI",
		"BLUESKY_CLIENT_ID",
		"BLUESKY_REDIRECT",
	} {
		vars[name] = getenv(name)
	}
	return vars
}

func devConfig(getenv func(string) string, localNetwork *localnet.Network) *atsession.DevConfig {
	dev, err := atsession.LoadDevConfig(getenv)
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

func webSources(getenv func(string) string, client *http.Client, port int, claudeConfig claude.Config) *websource.Service {
	cfg := websource.Config{GenerationsPerHour: websource.GenerationsPerReaderHour}
	base, err := websource.PublicBaseURL(getenv, port)
	if err == nil {
		cfg.PublicBaseURL = base
		cfg.ModelDailyUSD, err = websource.ModelDailyUSD(getenv)
	}
	if err == nil {
		cfg.PollInterval, err = websource.PollInterval(getenv)
	}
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
