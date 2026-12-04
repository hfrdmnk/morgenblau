package websource

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/claude"
	"app/webfeed"
)

const ModelCallTimeout = 25 * time.Second

const GenerationsPerReaderHour = 20

func PublicBaseURL(getenv func(string) string, port int) (string, error) {
	if raw := strings.TrimSpace(getenv("PUBLIC_BASE_URL")); raw != "" {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil ||
			strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
			return "", fmt.Errorf("PUBLIC_BASE_URL must be a bare http(s) origin, got %q", raw)
		}
		return u.Scheme + "://" + u.Host, nil
	}
	if getenv("APP_ENV") == "local" {
		return "http://127.0.0.1:" + strconv.Itoa(port), nil
	}
	u, err := url.Parse(strings.TrimSpace(getenv("BLUESKY_CLIENT_ID")))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return "", errors.New("set PUBLIC_BASE_URL, or BLUESKY_CLIENT_ID to an HTTPS metadata URL, outside APP_ENV=local")
	}
	return "https://" + u.Host, nil
}

func ModelDailyUSD(getenv func(string) string) (float64, error) {
	raw := strings.TrimSpace(getenv("WEB_MODEL_DAILY_USD"))
	if raw == "" {
		return 1, nil
	}
	usd, err := strconv.ParseFloat(raw, 64)
	if err != nil || usd < 0 || math.IsNaN(usd) || math.IsInf(usd, 0) {
		return 0, fmt.Errorf("WEB_MODEL_DAILY_USD must be a dollar amount of 0 or more, got %q", raw)
	}
	return usd, nil
}

func PollInterval(getenv func(string) string) (time.Duration, error) {
	raw := strings.TrimSpace(getenv("WEB_POLL_INTERVAL_MINUTES"))
	if raw == "" {
		return 30 * time.Minute, nil
	}
	minutes, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("WEB_POLL_INTERVAL_MINUTES must be a whole number of minutes, got %q", raw)
	}
	return time.Duration(minutes) * time.Minute, nil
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
