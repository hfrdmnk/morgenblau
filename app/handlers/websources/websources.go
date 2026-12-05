package websources

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/websource"
)

func Feed(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS, PATCH")
	h.Set("Access-Control-Allow-Headers", "Accept, Authorization, Content-Type, X-CSRF-Token")
	h.Set("Access-Control-Allow-Credentials", "false")
	services.From(r.Context()).WebSources.PublicFeedHandler().ServeHTTP(w, r)
}

type generate struct {
	URL       string `json:"url"`
	AnchorURL string `json:"anchorUrl"`
}

type itemWire struct {
	URL   string     `json:"url"`
	Title string     `json:"title"`
	Date  *time.Time `json:"date"`
}

type sourceWire struct {
	ID             string                    `json:"id"`
	FeedURL        string                    `json:"feedUrl"`
	Title          string                    `json:"title"`
	SiteURL        string                    `json:"siteUrl"`
	Health         websource.Health          `json:"health"`
	HealthReason   string                    `json:"healthReason"`
	NeedsAnchor    bool                      `json:"needsAnchor"`
	Items          []itemWire                `json:"items"`
	ItemCount      int                       `json:"itemCount"`
	AnchorRejected websource.AnchorRejection `json:"anchorRejected,omitempty"`
}

func (f *generate) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.URL, rule.Required.Message("url is required")))
}

func Store(r *web.Request) *web.Response {
	body, err := r.Validate[generate]()
	if err != nil {
		return web.Fail(err)
	}
	body.URL = strings.TrimSpace(body.URL)
	ctx := context.WithoutCancel(r.Context())
	preview, err := services.From(r).WebSources.Create(ctx, models.CurrentUser(r).ID, body.URL, strings.TrimSpace(body.AnchorURL))
	if err != nil {
		return fail(r, generationFailure(ctx, body.URL, err))
	}
	wire := previewWire(preview)
	if r.ExpectsJSON() {
		return web.JSON(wire)
	}
	inertia.Flash(r, "generated", wire)
	return web.Back()
}

type failure struct {
	status     int
	code       string
	field      string
	message    string
	retryAfter string
}

func fail(r *web.Request, f failure) *web.Response {
	if !r.ExpectsJSON() {
		return web.Invalid(f.field, f.message)
	}
	res := web.JSON(map[string]string{"code": f.code, "message": f.message}).WithStatus(f.status)
	if f.retryAfter != "" {
		res = res.WithHeader("Retry-After", f.retryAfter)
	}
	return res
}

func coded(status int, code, message string) failure {
	return failure{status: status, code: code, field: code, message: message}
}

func generationFailure(ctx context.Context, listingURL string, err error) failure {
	var limited *websource.RateLimitError
	switch {
	case errors.As(err, &limited):
		f := coded(http.StatusTooManyRequests, "rate_limited", "You've generated a lot of feeds recently. Try again later.")
		f.retryAfter = strconv.Itoa(int(math.Ceil(limited.RetryAfter.Seconds())))
		return f
	case errors.Is(err, websource.ErrSetupInFlight):
		f := coded(http.StatusTooManyRequests, "setup_in_flight", "Morgenblau is still generating your last feed. Try again when it finishes.")
		f.retryAfter = "10"
		return f
	case errors.Is(err, websource.ErrBusy):
		f := coded(http.StatusServiceUnavailable, "unavailable", "Feed generation is busy. Try again in a minute.")
		f.retryAfter = "30"
		return f
	case errors.Is(err, websource.ErrInvalidURL):
		return failure{status: http.StatusBadRequest, code: "invalid_request", field: "url", message: "Enter a web address that starts with http:// or https://"}
	case errors.Is(err, websource.ErrUnreachable):
		slog.WarnContext(ctx, "web sources: site unreachable", "url", listingURL, "err", err)
		return coded(http.StatusBadGateway, "upstream_error", "Couldn't reach that site")
	case errors.Is(err, websource.ErrBrowserBuilt):
		return coded(http.StatusUnprocessableEntity, "browser_built", "This site builds its post list in the browser, so Morgenblau can't follow it yet.")
	case errors.Is(err, websource.ErrGeneration):
		slog.WarnContext(ctx, "web sources: generation failed", "url", listingURL, "err", err)
		return coded(http.StatusBadGateway, "upstream_error", "Couldn't read that page")
	case errors.Is(err, websource.ErrUnavailable):
		return coded(http.StatusServiceUnavailable, "unavailable", "Feed generation isn't available yet")
	}
	laravel.Report(ctx, fmt.Errorf("web sources: create %s: %w", listingURL, err))
	return coded(http.StatusInternalServerError, "internal_error", "internal error")
}

func previewWire(p websource.Preview) sourceWire {
	src := p.Source
	out := sourceWire{
		ID: src.ID, FeedURL: src.FeedURL, Title: src.Title, SiteURL: src.SiteURL, Health: src.Health,
		HealthReason: src.HealthReason, NeedsAnchor: src.NeedsAnchor, Items: []itemWire{}, ItemCount: p.ItemCount,
		AnchorRejected: p.AnchorRejected,
	}
	for _, it := range p.Items {
		item := itemWire{URL: it.URL, Title: it.Title}
		if !it.Date.IsZero() {
			item.Date = &it.Date
		}
		out.Items = append(out.Items, item)
	}
	return out
}
