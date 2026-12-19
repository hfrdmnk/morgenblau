package newsletters_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/webtest"

	"app/models"
	"app/newsletters"
	"app/safehttp"
	"app/services"
	"app/tests"
)

func TestGuestsAreSentToSignInFromEveryNewsletterRoute(t *testing.T) {
	client := newClient(t)

	guest := client.WithoutRedirects()
	guest.Get("/sources/newsletters/source").AssertRedirect("/login")
	guest.Patch("/sources/newsletters/source", url.Values{"title": {"Renamed"}}).AssertRedirect("/login")
	guest.Post("/newsletters/address", nil).AssertRedirect("/login")
	guest.Post("/newsletter-saves", url.Values{"messageId": {"message"}}).AssertRedirect("/login")
	guest.Post("/newsletters/messages/message/open", nil).AssertRedirect("/login")
	client.Get("/api/newsletter-assets/token").AssertUnauthorized()
}

func TestTheNewsletterSourcePageShowsTheSourceAndItsIssues(t *testing.T) {
	client := newClient(t)
	reader := signInReader(t, client)
	deliver(t, client, reader.address, issue(1))
	client.Travel(time.Hour)
	latest := deliver(t, client, reader.address, issue(2))

	reader.Get("/sources/newsletters/"+latest.SourceID).AssertOK().
		AssertHeader("Cache-Control", "private, no-store").
		AssertInertia("Sources/Newsletter").
		AssertProp("id", latest.SourceID).
		AssertProp("auth.user.newsletterAddress", reader.address).
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Scope("source", func(source *webtest.JSON) {
				source.Equals("id", latest.SourceID).
					Equals("kind", "newsletter").
					Equals("title", "Example Weekly").
					Equals("senderAddress", "hello@example.com").
					Equals("canUnsubscribe", true).
					Equals("status", "active").
					Equals("issueCount", 2).
					Equals("latestEntrySlug", latest.Slug).
					Etc()
			}).
				Count("entries", 2).
				First("entries", func(entry *webtest.JSON) {
					entry.Equals("id", latest.ID).
						Equals("entrySlug", latest.Slug).
						Equals("title", "Issue 2").
						Equals("contentType", "newsletter").
						Has("publishedAt")
				})
		})
}

func TestAnotherReadersNewsletterIsNotFoundOnEveryVerb(t *testing.T) {
	client := newClient(t)
	alice := signInReader(t, client)
	message := deliver(t, client, alice.address, issue(1))
	saveID, err := newsletters.SaveMessage(client.Context(), alice.user.ID, message.ID)
	if err != nil {
		t.Fatal(err)
	}
	asset, err := db.Table("newsletter_inline_assets").First[models.NewsletterInlineAsset](client.Context())
	if err != nil {
		t.Fatal(err)
	}
	sender := unsubscribeServer(t, client, http.StatusOK)
	pointUnsubscribeAt(t, client, message.SourceID, sender.URL)
	bob := signInReader(t, client)

	for name, unknown := range map[string]struct{ source, message, save, token string }{
		"another reader's": {message.SourceID, message.ID, saveID, asset.ID},
		"unknown":          {"01JZZZZZZZZZZZZZZZZZZZZZZZ", "01JZZZZZZZZZZZZZZZZZZZZZZZ", "01JZZZZZZZZZZZZZZZZZZZZZZZ", "missing"},
	} {
		t.Run(name, func(t *testing.T) {
			source, msg := "/sources/newsletters/"+unknown.source, "/newsletters/messages/"+unknown.message
			bob.Get(source).AssertNotFound()
			bob.Patch(source, url.Values{"title": {"Mine now"}}).AssertNotFound()
			bob.Delete(source).AssertNotFound()
			bob.Post(source+"/stop", nil).AssertNotFound()
			bob.Delete(source + "/stop").AssertNotFound()
			bob.Post(source+"/unsubscribe", nil).AssertNotFound()
			bob.Post(msg+"/images", nil).AssertNotFound()
			bob.Post(msg+"/move", url.Values{"newSourceTitle": {"Mine now"}}).AssertNotFound()
			bob.Post(msg+"/open", nil).AssertNotFound()
			bob.Post("/newsletter-saves", url.Values{"messageId": {unknown.message}}).AssertNotFound()
			bob.PatchJSON("/newsletter-saves/"+unknown.save, map[string][]string{"tags": {"mine"}}).AssertNotFound()
			bob.Delete("/newsletter-saves/" + unknown.save).AssertNotFound()
			bob.Get("/api/newsletter-assets/" + unknown.token).AssertNotFound()
		})
	}

	if sender.calls() != 0 {
		t.Fatalf("unsubscribe requests = %d, want none for another reader's newsletter", sender.calls())
	}
	client.AssertDatabaseHas("newsletter_sources", db.Values{"id": message.SourceID, "title": "Example Weekly", "status": "active", "deleted_at": nil})
	client.AssertDatabaseHas("newsletter_messages", db.Values{"id": message.ID, "source_id": message.SourceID, "remote_images_allowed": false})
	client.AssertDatabaseHas("newsletter_saves", db.Values{"id": saveID, "user_id": alice.user.ID})
	client.AssertDatabaseCount("newsletter_saves", 1)
	client.AssertDatabaseCount("newsletter_sources", 1)
	client.AssertDatabaseCount("entry_opens", 0)
}

func TestUpdatingANewsletterChangesOnlyTheFieldsItSends(t *testing.T) {
	client := newClient(t)
	reader := signInReader(t, client)
	message := deliver(t, client, reader.address, issue(1))
	page := "/sources/newsletters/" + message.SourceID
	back := reader.WithoutRedirects().From(page)

	back.PatchJSON(page, map[string]any{"tags": []string{"Weekly", "Long reads"}}).AssertRedirect(page)
	back.PatchJSON(page, map[string]any{"title": "Renamed Weekly"}).AssertRedirect(page)
	back.PatchJSON(page, map[string]any{"primary": true}).AssertRedirect(page)

	reader.Get(page).AssertInertiaMatches(func(props *webtest.JSON) {
		props.Scope("source", func(source *webtest.JSON) {
			source.Equals("title", "Renamed Weekly").Equals("primary", true).Equals("tags", []string{"Weekly", "Long reads"}).Etc()
		})
	})
	back.PatchJSON(page, map[string]any{"title": ""}).AssertInvalid("title")
	back.PatchJSON(page, map[string]any{"tags": strings.Split("a,b,c,d,e,f,g,h,i,j,k", ",")}).AssertInvalid("tags")
	back.PatchJSON(page, map[string]any{"tags": []string{strings.Repeat("t", newsletters.MaxTagLength+1)}}).AssertInvalid("tags.0")
	client.AssertDatabaseHas("newsletter_sources", db.Values{"id": message.SourceID, "title": "Renamed Weekly"})
}

func TestTheSourcesPageAndCommandMenuListNewslettersByStatus(t *testing.T) {
	client := newClient(t)
	reader := signInReader(t, client)
	message := deliver(t, client, reader.address, issue(1))
	reader.WithoutRedirects().From("/sources").Post("/sources/newsletters/"+message.SourceID+"/stop", nil)

	reader.Get("/sources?view=newsletters").AssertOK().AssertInertia("Sources/Index").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("newsletters.active", 0).Count("newsletters.stopped", 1).Etc()
		})
	reader.GetJSON("/sources/newsletters").AssertOK().
		AssertJSONCount("active", 0).
		AssertJSONPath("stopped.0.id", message.SourceID)
}

func TestStoppingANewsletterRemovesUnsavedIssuesUntilItResumes(t *testing.T) {
	client := newClient(t)
	reader := signInReader(t, client)
	saved := deliver(t, client, reader.address, issue(1))
	client.Travel(time.Minute)
	unsaved := deliver(t, client, reader.address, issue(2))
	if _, err := newsletters.SaveMessage(client.Context(), reader.user.ID, saved.ID); err != nil {
		t.Fatal(err)
	}
	page := "/sources/newsletters/" + saved.SourceID
	back := reader.WithoutRedirects().From(page)

	back.Post(page+"/stop", nil).AssertRedirect(page)
	client.AssertDatabaseHas("newsletter_sources", db.Values{"id": saved.SourceID, "status": "stopped"})
	client.AssertDatabaseHas("newsletter_messages", db.Values{"id": saved.ID})
	client.AssertDatabaseMissing("newsletter_messages", db.Values{"id": unsaved.ID})

	back.Delete(page + "/stop").AssertRedirect(page)
	client.AssertDatabaseHas("newsletter_sources", db.Values{"id": saved.SourceID, "status": "active"})
}

func TestDeletingANewsletterNeverContactsTheSender(t *testing.T) {
	client := newClient(t)
	reader := signInReader(t, client)
	message := deliver(t, client, reader.address, issue(1))
	sender := unsubscribeServer(t, client, http.StatusOK)
	pointUnsubscribeAt(t, client, message.SourceID, sender.URL)
	page := "/sources/newsletters/" + message.SourceID

	reader.WithoutRedirects().From(page).Delete(page).AssertRedirect("/sources")

	if sender.calls() != 0 {
		t.Fatalf("unsubscribe requests = %d, want none", sender.calls())
	}
	reader.Get(page).AssertNotFound()
	client.AssertDatabaseMissing("newsletter_messages", db.Values{"id": message.ID})
}

func TestUnsubscribeDeletesTheNewsletterOnlyAfterTheSenderConfirms(t *testing.T) {
	client := newClient(t)
	reader := signInReader(t, client)
	message := deliver(t, client, reader.address, issue(1))
	page := "/sources/newsletters/" + message.SourceID
	back := reader.WithoutRedirects().From(page)
	refused := "The newsletter didn’t confirm the unsubscribe, so nothing was changed."

	for _, status := range []int{http.StatusInternalServerError, http.StatusFound} {
		sender := unsubscribeServer(t, client, status)
		pointUnsubscribeAt(t, client, message.SourceID, sender.URL)
		back.Post(page+"/unsubscribe", nil).AssertInvalidMessage("unsubscribe", refused)
		if sender.calls() != 1 {
			t.Fatalf("status %d: unsubscribe requests = %d, want 1", status, sender.calls())
		}
		client.AssertDatabaseHas("newsletter_sources", db.Values{"id": message.SourceID, "deleted_at": nil})
	}

	sender := unsubscribeServer(t, client, http.StatusOK)
	pointUnsubscribeAt(t, client, message.SourceID, sender.URL)
	back.Post(page+"/unsubscribe", nil).AssertRedirect("/sources")
	if got := sender.lastBody(); got != "List-Unsubscribe=One-Click" {
		t.Fatalf("unsubscribe body = %q, want the RFC 8058 one-click body", got)
	}
	if sender.agent != safehttp.UserAgent {
		t.Fatalf("unsubscribe User-Agent = %q, want Morgenblau's", sender.agent)
	}
	reader.Get(page).AssertNotFound()
}

func TestUnsubscribeExplainsWhenTheNewsletterHasNoOneClickLink(t *testing.T) {
	client := newClient(t)
	reader := signInReader(t, client)
	message := deliver(t, client, reader.address, strings.Replace(issue(1), "List-Unsubscribe-Post: List-Unsubscribe=One-Click\r\n", "", 1))
	page := "/sources/newsletters/" + message.SourceID

	reader.WithoutRedirects().From(page).Post(page+"/unsubscribe", nil).
		AssertInvalidMessage("unsubscribe", "This newsletter doesn’t offer one-click unsubscribe.")
	client.AssertDatabaseHas("newsletter_sources", db.Values{"id": message.SourceID, "deleted_at": nil})
}

func TestRemoteImagesLoadOnlyForTheMessageTheReaderAllows(t *testing.T) {
	client := newClient(t)
	reader := signInReader(t, client)
	first := deliver(t, client, reader.address, issue(1))
	client.Travel(time.Minute)
	second := deliver(t, client, reader.address, issue(2))
	if !first.HasBlockedRemoteImages || strings.Contains(*first.BodyHTMLBlocked, "images.example.com") {
		t.Fatalf("delivered message shows its remote image before consent: %+v", first)
	}
	entry := "/entry/" + first.Slug

	reader.WithoutRedirects().From(entry).Post("/newsletters/messages/"+first.ID+"/images", nil).AssertRedirect(entry)

	client.AssertDatabaseHas("newsletter_messages", db.Values{"id": first.ID, "remote_images_allowed": true})
	client.AssertDatabaseHas("newsletter_messages", db.Values{"id": second.ID, "remote_images_allowed": false})
	allowed, err := newsletters.MessageBySlug(client.Context(), reader.user.ID, first.Slug)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(*allowed.Body, "https://images.example.com/pixel.png") {
		t.Fatalf("allowed body = %q, want the remote image", *allowed.Body)
	}
}

func TestMovingAnIssueNeedsExactlyOneDestination(t *testing.T) {
	client := newClient(t)
	reader := signInReader(t, client)
	message := deliver(t, client, reader.address, issue(1))
	move := "/newsletters/messages/" + message.ID + "/move"
	back := reader.WithoutRedirects().From("/sources/newsletters/" + message.SourceID)

	back.Post(move, nil).AssertInvalid("sourceId")
	back.Post(move, url.Values{"sourceId": {message.SourceID}, "newSourceTitle": {"Elsewhere"}}).AssertInvalid("sourceId")
	back.Post(move, url.Values{"newSourceTitle": {"  Elsewhere  "}}).AssertRedirect("/sources/newsletters/" + message.SourceID)

	moved, err := db.Table("newsletter_sources").WhereEq("title", "Elsewhere").First[models.NewsletterSource](client.Context())
	if err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("newsletter_messages", db.Values{"id": message.ID, "source_id": moved.ID})
}

func TestOpeningAnIssueRecordsAnOpenForItsReader(t *testing.T) {
	client := newClient(t)
	reader := signInReader(t, client)
	message := deliver(t, client, reader.address, issue(1))

	reader.Post("/newsletters/messages/"+message.ID+"/open", nil).AssertNoContent()

	client.AssertDatabaseHas("entry_opens", db.Values{"user_id": reader.user.ID, "newsletter_message_id": message.ID})
}

func TestNewsletterSaveStaysPrivateWhenTheMessageHasAPublicWebURL(t *testing.T) {
	client := newClient(t)
	reader := signInReader(t, client)
	message := deliver(t, client, reader.address, issue(42))
	entry, err := newsletters.MessageBySlug(client.Context(), reader.user.ID, message.Slug)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(wire, &fields); err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["url"]; ok || !strings.Contains(*entry.Body, "https://letters.example.com/issues/42") {
		t.Fatalf("entry = %s, want the web link in the body and no url the public save path would accept", wire)
	}
	page := "/sources/newsletters/" + message.SourceID

	saved := reader.From(page).Post("/newsletter-saves", url.Values{"messageId": {message.ID}}).AssertOK().AssertInertia("Sources/Newsletter")

	saves, err := newsletters.Saves(client.Context(), reader.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(saves) != 1 || saves[0].Kind != "newsletter" || saves[0].MessageID != message.ID {
		t.Fatalf("saves = %+v, want one private newsletter save", saves)
	}
	saved.AssertFlash("newsletterSaveId", saves[0].ID)
	client.AssertDatabaseCount("saves", 0)
	if commits := reader.pds.Commits(); len(commits) != 0 {
		t.Fatalf("PDS commits = %+v, want none", commits)
	}
}

func TestNewsletterSaveTagsAndRemovalStayWithTheSave(t *testing.T) {
	client := newClient(t)
	reader := signInReader(t, client)
	message := deliver(t, client, reader.address, issue(1))
	saveID, err := newsletters.SaveMessage(client.Context(), reader.user.ID, message.ID)
	if err != nil {
		t.Fatal(err)
	}
	save := "/newsletter-saves/" + saveID
	back := reader.WithoutRedirects().From("/library")

	back.PatchJSON(save, map[string]any{"tags": []string{" Later ", "later", "Essays"}}).AssertRedirect("/library")
	tags, err := newsletters.SaveTags(client.Context(), reader.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(tags, ",") != "Later,Essays" {
		t.Fatalf("save tags = %v, want trimmed and deduplicated", tags)
	}
	back.PatchJSON(save, map[string]any{}).AssertInvalid("tags")

	back.Delete(save).AssertRedirect("/library")
	client.AssertDatabaseCount("newsletter_saves", 0)
	if commits := reader.pds.Commits(); len(commits) != 0 {
		t.Fatalf("PDS commits = %+v, want none", commits)
	}
}

func TestInlineAssetsAreServedOnlyToTheirReaderAndNeverCached(t *testing.T) {
	client := newClient(t)
	reader := signInReader(t, client)
	deliver(t, client, reader.address, issue(1))
	asset, err := db.Table("newsletter_inline_assets").First[models.NewsletterInlineAsset](client.Context())
	if err != nil {
		t.Fatal(err)
	}

	reader.Get("/api/newsletter-assets/"+asset.ID).AssertOK().
		AssertHeader("Content-Type", "image/png").
		AssertHeader("Cache-Control", "private, no-store").
		AssertHeader("X-Content-Type-Options", "nosniff").
		AssertHeader("ETag", `"`+asset.ContentHash+`"`).
		AssertSee("\x89PNG")
}

func TestTheReadersProfileCreatesTheAddressAndSharesItWithEveryPage(t *testing.T) {
	client := newClient(t)
	reader, user, _ := tests.SignIn(t, client)

	page := reader.Get("/sources/newsletters/missing").AssertNotFound().AssertInertia("Error")

	address, err := newsletters.Address(client.Context(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	page.AssertProp("auth.user.newsletterAddress", address)
	reader.Get("/sources/newsletters/missing").AssertProp("auth.user.newsletterAddress", address)
	client.AssertDatabaseCount("newsletter_addresses", 1)
}

func TestCreatingTheAddressKeepsTheOneTheReaderHas(t *testing.T) {
	client := newClient(t)
	reader, user, _ := tests.SignIn(t, client)

	reader.WithoutRedirects().From("/settings/general").Post("/newsletters/address", nil).AssertRedirect("/settings/general")
	address, err := newsletters.Address(client.Context(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	reader.WithoutRedirects().From("/settings/general").Post("/newsletters/address", nil).AssertRedirect("/settings/general")
	client.AssertDatabaseCount("newsletter_addresses", 1)
	if again, _ := newsletters.Address(client.Context(), user.ID); again != address {
		t.Fatalf("address changed from %q to %q", address, again)
	}
}

func TestTheAddressIsUnavailableWithoutDelivery(t *testing.T) {
	client := newClient(t)
	setConfig(client, newsletters.Config{})
	reader, _, _ := tests.SignIn(t, client)

	reader.Post("/newsletters/address", nil).AssertNotFound()
	reader.Get("/sources/newsletters/missing").AssertProp("auth.user.newsletterAddress", nil)
	client.AssertDatabaseCount("newsletter_addresses", 0)
}

type recordingSender struct {
	*httptest.Server
	mu     sync.Mutex
	bodies []string
	agent  string
}

func (s *recordingSender) calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.bodies)
}

func (s *recordingSender) lastBody() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.bodies) == 0 {
		return ""
	}
	return s.bodies[len(s.bodies)-1]
}

func unsubscribeServer(t *testing.T, client interface{ Context() context.Context }, status int) *recordingSender {
	t.Helper()
	sender := &recordingSender{}
	sender.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sender.mu.Lock()
		sender.bodies = append(sender.bodies, string(body))
		sender.agent = r.UserAgent()
		sender.mu.Unlock()
		if status == http.StatusFound {
			http.Redirect(w, r, "/confirmed", status)
			return
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(sender.Close)
	parsed, _ := url.Parse(sender.URL)
	port, _ := strconv.Atoi(parsed.Port())
	services.From(client.Context()).SafeClient = safehttp.NewClient(5*time.Second, 5, safehttp.WithAllowLoopbackPorts(port))
	return sender
}

func pointUnsubscribeAt(t *testing.T, client interface{ Context() context.Context }, sourceID, target string) {
	t.Helper()
	if _, err := db.Table("newsletter_sources").WhereEq("id", sourceID).Update(client.Context(), db.Values{"unsubscribe_url": target + "/unsubscribe"}); err != nil {
		t.Fatal(err)
	}
}
