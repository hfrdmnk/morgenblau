package webfeeds_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/tests"
	"app/websource"
)

func generateFrom(t *testing.T, gen websource.Generator, perHour int) (*laraveltest.Client, models.User) {
	t.Helper()
	client := newClient(t)
	client.TravelTo(testNow)
	install(client, gen, perHour)
	reader, user, _ := tests.SignIn(t, client)
	return reader, user
}

func postSource(reader *laraveltest.Client, form url.Values) *webtest.Response {
	return reader.From(page).Post("/web-sources", form)
}

func TestGuestsCannotGenerateFeeds(t *testing.T) {
	client := newClient(t)
	gen := &generator{generated: exampleGenerated()}
	install(client, gen, 0)

	client.WithoutRedirects().Post("/web-sources", url.Values{"url": {"https://news.example.com/"}}).AssertRedirect("/login")
	if len(gen.setups) != 0 {
		t.Errorf("setups = %v for a guest", gen.setups)
	}
}

func TestGeneratingFlashesThePreviewBackToThePage(t *testing.T) {
	gen := &generator{generated: exampleGenerated()}
	reader, user := generateFrom(t, gen, 0)

	reader.WithoutRedirects().From(page).Post("/web-sources", url.Values{"url": {" https://news.example.com/?utm_source=x "}}).
		AssertRedirect(page)
	res := reader.Get(page).AssertOK().AssertInertia("Error")
	id := res.Flash[string]("generated.id")
	res.AssertFlash("generated", map[string]any{
		"id":           id,
		"feedUrl":      publicBase + "/feed/" + id,
		"title":        "Example Publication",
		"siteUrl":      "https://news.example.com/",
		"health":       "ok",
		"healthReason": "",
		"needsAnchor":  false,
		"items": []map[string]any{
			{"url": "https://news.example.com/posts/second", "title": "Second post", "date": "2026-10-08T08:00:00Z"},
			{"url": "https://news.example.com/posts/first", "title": "First post", "date": nil},
		},
		"itemCount": 2,
	})
	if want := []string{"https://news.example.com/|"}; fmt.Sprint(gen.setups) != fmt.Sprint(want) {
		t.Errorf("setups = %v, want %v", gen.setups, want)
	}
	reader.AssertDatabaseHas("web_sources", map[string]any{"id": id, "created_by_user_id": user.ID})
}

func TestGeneratingAnswersJSONClientsWithTheAppWire(t *testing.T) {
	reader, _ := generateFrom(t, &generator{generated: exampleGenerated()}, 0)

	res := reader.PostJSON("/web-sources", map[string]string{"url": "https://news.example.com/"}).AssertOK()
	var body struct{ ID string }
	if err := json.Unmarshal([]byte(res.Body), &body); err != nil {
		t.Fatal(err)
	}
	want := `{"id":"` + body.ID + `","feedUrl":"https://app.example.com/feed/` + body.ID + `","title":"Example Publication","siteUrl":"https://news.example.com/",` +
		`"health":"ok","healthReason":"","needsAnchor":false,` +
		`"items":[{"url":"https://news.example.com/posts/second","title":"Second post","date":"2026-10-08T08:00:00Z"},{"url":"https://news.example.com/posts/first","title":"First post","date":null}],` +
		`"itemCount":2}`
	if got := res.Body; got != want && got != want+"\n" {
		t.Errorf("body =\n%s\nwant\n%s", got, want)
	}
}

func TestASiteThatBlocksUsIsAPreviewNotAnError(t *testing.T) {
	blocked := exampleGenerated()
	blocked.Health, blocked.HealthReason, blocked.Items = websource.HealthBlockedBySite, "The site asked crawlers to stay away", nil
	reader, _ := generateFrom(t, &generator{generated: blocked}, 0)

	res := postSource(reader, url.Values{"url": {"https://news.example.com/"}}).AssertOK()
	res.AssertFlash("generated.health", "blocked_by_site").
		AssertFlash("generated.items", []any{}).
		AssertFlash("generated.itemCount", 0)
}

func TestPointingAtAPostRegeneratesAroundIt(t *testing.T) {
	unsure := exampleGenerated()
	unsure.Health, unsure.HealthReason = websource.HealthNeedsAttention, "Morgenblau isnât sure which links are posts"
	gen := &generator{generated: unsure}
	reader, _ := generateFrom(t, gen, 0)

	res := postSource(reader, url.Values{"url": {"https://news.example.com/"}}).AssertOK()
	id := res.Flash[string]("generated.id")
	res.AssertFlash("generated.needsAnchor", true).AssertFlash("generated.health", "needs_attention")

	anchored := exampleGenerated()
	anchored.AnchorOnPage = true
	gen.generated = anchored
	postSource(reader, url.Values{"url": {"https://news.example.com/"}, "anchorUrl": {"https://news.example.com/posts/first"}}).
		AssertOK().
		AssertFlash("generated.id", id).
		AssertFlash("generated.health", "ok").
		AssertFlash("generated.needsAnchor", false)
	if got := gen.setups[len(gen.setups)-1]; got != "https://news.example.com/|https://news.example.com/posts/first" {
		t.Errorf("anchored setup = %q", got)
	}
}

func TestAPostOthersFollowMustBeOnThePageToChangeTheirFeed(t *testing.T) {
	unsure := exampleGenerated()
	unsure.Health = websource.HealthNeedsAttention
	gen := &generator{generated: unsure}
	reader, _ := generateFrom(t, gen, 0)
	id := postSource(reader, url.Values{"url": {"https://news.example.com/"}}).AssertOK().Flash[string]("generated.id")
	feed := reader.Create(factories.Feed, func(f *models.Feed) { f.FeedURL = publicBase + "/feed/" + id })
	reader.Create(factories.Subscription, func(s *models.Subscription) { s.FeedID = feed.ID })

	gen.generated = exampleGenerated()
	postSource(reader, url.Values{"url": {"https://news.example.com/"}, "anchorUrl": {"https://news.example.com/related/a"}}).
		AssertOK().
		AssertFlash("generated.anchorRejected", "not_on_page").
		AssertFlash("generated.health", "needs_attention").
		AssertFlash("generated.itemCount", 2)
}

func TestGenerationFailuresComeBackAsErrorsKeyedByCode(t *testing.T) {
	for _, tc := range []struct {
		name, url   string
		err         error
		status      int
		code, field string
		message     string
		retryAfter  string
	}{
		{"invalid url", "ftp://news.example.com/", nil, http.StatusBadRequest, "invalid_request", "url", "Enter a web address that starts with http:// or https://", ""},
		{"unreachable", "https://news.example.com/", fmt.Errorf("%w: dial tcp: connection refused", websource.ErrUnreachable), http.StatusBadGateway, "upstream_error", "upstream_error", "Couldnât reach that site", ""},
		{"browser built", "https://news.example.com/", websource.ErrBrowserBuilt, http.StatusUnprocessableEntity, "browser_built", "browser_built", "This site builds its post list in the browser, so Morgenblau canât follow it yet.", ""},
		{"generation failed", "https://news.example.com/", errors.New("refused"), http.StatusBadGateway, "upstream_error", "upstream_error", "Couldnât read that page", ""},
		{"every setup slot busy", "https://news.example.com/", websource.ErrBusy, http.StatusServiceUnavailable, "unavailable", "unavailable", "Feed generation is busy. Try again in a minute.", "30"},
		{"setup still running", "https://news.example.com/", websource.ErrSetupInFlight, http.StatusTooManyRequests, "setup_in_flight", "setup_in_flight", "Morgenblau is still generating your last feed. Try again when it finishes.", "10"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader, _ := generateFrom(t, &generator{generated: exampleGenerated(), err: tc.err}, 0)

			postSource(reader, url.Values{"url": {tc.url}}).AssertOK().AssertInvalidMessage(tc.field, tc.message)

			res := reader.PostJSON("/web-sources", map[string]string{"url": tc.url}).
				AssertStatus(tc.status).
				AssertExactJSON(map[string]string{"code": tc.code, "message": tc.message})
			if got := res.Header.Get("Retry-After"); got != tc.retryAfter {
				t.Errorf("Retry-After = %q, want %q", got, tc.retryAfter)
			}
		})
	}
}

func TestGeneratingWithoutAURLIsInvalid(t *testing.T) {
	reader, _ := generateFrom(t, &generator{generated: exampleGenerated()}, 0)

	postSource(reader, url.Values{"url": {"  "}}).AssertOK().AssertInvalidMessage("url", "url is required")
	reader.PostJSON("/web-sources", map[string]string{"url": "  "}).AssertUnprocessable().
		AssertExactJSON(map[string]any{"message": "url is required", "errors": map[string]any{"url": []any{"url is required"}}})
}

func TestGeneratingWithoutAGeneratorIsUnavailable(t *testing.T) {
	client := newClient(t)
	reader, _, _ := tests.SignIn(t, client)
	install(client, nil, 0)

	postSource(reader, url.Values{"url": {"https://news.example.com/"}}).AssertOK().
		AssertInvalidMessage("unavailable", "Feed generation isnât available yet")
	reader.PostJSON("/web-sources", map[string]string{"url": "https://news.example.com/"}).
		AssertServiceUnavailable().
		AssertExactJSON(map[string]string{"code": "unavailable", "message": "Feed generation isnât available yet"})
}

func TestAStorageFailureIsAnInternalError(t *testing.T) {
	broken := exampleGenerated()
	broken.Recipe = json.RawMessage(`{`)
	reader, _ := generateFrom(t, &generator{generated: broken}, 0)

	reader.PostJSON("/web-sources", map[string]string{"url": "https://news.example.com/"}).
		AssertInternalServerError().
		AssertExactJSON(map[string]string{"code": "internal_error", "message": "internal error"})
}

func TestEachReaderMayGenerateAFixedNumberOfFeedsAnHour(t *testing.T) {
	reader, _ := generateFrom(t, &generator{generated: exampleGenerated()}, 1)

	postSource(reader, url.Values{"url": {"https://news.example.com/"}}).AssertOK().AssertValid()
	postSource(reader, url.Values{"url": {"https://other.example.com/"}}).AssertOK().
		AssertInvalidMessage("rate_limited", "Youâve generated a lot of feeds recently. Try again later.")
	res := reader.PostJSON("/web-sources", map[string]string{"url": "https://third.example.com/"}).
		AssertTooManyRequests().
		AssertExactJSON(map[string]string{"code": "rate_limited", "message": "Youâve generated a lot of feeds recently. Try again later."})
	if got := res.Header.Get("Retry-After"); got != "3600" {
		t.Errorf("Retry-After = %q, want the hour's whole seconds", got)
	}

	reader.Travel(61 * time.Minute)
	postSource(reader, url.Values{"url": {"https://other.example.com/"}}).AssertOK().AssertValid()
}

func TestASetupOutlivesTheRequestThatStartedIt(t *testing.T) {
	var closeDialog context.CancelFunc
	var cancelled error
	gen := &generator{generated: exampleGenerated(), during: func(ctx context.Context) {
		closeDialog()
		cancelled = ctx.Err()
	}}
	reader, _ := generateFrom(t, gen, 0)

	reader.WithContext(func(ctx context.Context) context.Context {
		ctx, closeDialog = context.WithCancel(ctx)
		return ctx
	}).PostJSON("/web-sources", map[string]string{"url": "https://news.example.com/"})
	if len(gen.setups) != 1 || cancelled != nil {
		t.Errorf("setups %v; closing the dialog cancelled a paid setup: %v", gen.setups, cancelled)
	}
}
