package websource

import (
	"context"
	"errors"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/config"

	"app/claude"
	"app/webfeed"
)

const ModelCallTimeout = 25 * time.Second

const GenerationsPerReaderHour = 20

func PublicBaseURL(env *config.Env, port int) (string, error) {
	if base := env.Value("PUBLIC_BASE_URL", "", bareOrigin); base != "" {
		return base, nil
	}
	if env.String("APP_ENV", "") == "local" {
		return "http://127.0.0.1:" + strconv.Itoa(port), nil
	}
	u, err := url.Parse(env.String("BLUESKY_CLIENT_ID", ""))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return "", errors.New("set PUBLIC_BASE_URL, or BLUESKY_CLIENT_ID to an HTTPS metadata URL, outside APP_ENV=local")
	}
	return "https://" + u.Host, nil
}

func bareOrigin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil ||
		strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("isn't a bare http(s) origin")
	}
	return u.Scheme + "://" + u.Host, nil
}

func ModelDailyUSD(env *config.Env) float64 {
	return env.Value("WEB_MODEL_DAILY_USD", 1.0, func(raw string) (float64, error) {
		usd, err := strconv.ParseFloat(raw, 64)
		if err != nil || usd < 0 || math.IsNaN(usd) || math.IsInf(usd, 0) {
			return 0, errors.New("isn't a dollar amount of 0 or more")
		}
		return usd, nil
	})
}

func PollInterval(env *config.Env) time.Duration {
	return time.Duration(env.Int("WEB_POLL_INTERVAL_MINUTES", 30)) * time.Minute
}

func NewGenerator(client webfeed.Doer, cfg claude.Config) (Generator, bool, error) {
	opts := webfeed.Options{Client: client}
	if cfg.APIKey == "" {
		return NewWebfeedGenerator(opts), false, nil
	}
	cfg.CallTimeout = ModelCallTimeout
	c, err := claude.New(cfg)
	if err != nil {
		return nil, false, err
	}
	opts.Model = ClaudeModel{c}
	return NewWebfeedGenerator(opts), true, nil
}

type ClaudeModel struct{ C *claude.Client }

func (m ClaudeModel) Complete(ctx context.Context, p webfeed.Prompt) (string, webfeed.Usage, error) {
	text, u, err := m.C.Complete(ctx, p.System, p.User, string(p.Effort))
	return text, webfeed.Usage{InputTokens: u.InputTokens, OutputTokens: u.OutputTokens, USD: u.USD}, err
}
