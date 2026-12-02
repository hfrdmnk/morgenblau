package newsletters_test

import (
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/db"

	"app/newsletters"
)

type capturedWebhook struct {
	mu        sync.Mutex
	body      string
	timestamp string
	signature string
	form      url.Values
}

func webhookReceiver(t *testing.T) (*httptest.Server, *capturedWebhook) {
	t.Helper()
	captured := &capturedWebhook{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(body))
		captured.mu.Lock()
		captured.body, captured.form = string(body), form
		captured.timestamp, captured.signature = r.Header.Get("X-Capsule-Timestamp"), r.Header.Get("X-Capsule-Signature")
		captured.mu.Unlock()
		if r.URL.Path != "/webhooks/postshiba" || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)
	return server, captured
}

func TestSendNewsletterPostsASignedSampleIssueToTheWebhook(t *testing.T) {
	client := newClient(t)
	server, captured := webhookReceiver(t)

	client.CommandArgs([]string{"newsletter:send", "--url", server.URL + "/webhooks/postshiba", "--to", "reader@news.example", "--subject", "A local issue"}).
		AssertSuccessful().
		AssertErrorOutputContains("Delivered")

	captured.mu.Lock()
	defer captured.mu.Unlock()
	if want := "sha256=" + hex.EncodeToString(newsletters.Sign(testSecret, captured.timestamp, []byte(captured.body))); captured.signature != want {
		t.Fatalf("signature = %q, want %q", captured.signature, want)
	}
	if envelope := captured.form.Get("envelope"); envelope != `{"rcpt_to":["reader@news.example"],"mail_from":"sample@sender.example"}` {
		t.Fatalf("envelope = %s", envelope)
	}
	for _, want := range []string{
		"Subject: A local issue",
		"To: reader@news.example",
		"Content-Type: multipart/related",
		`src="cid:morgenblau-sample-image"`,
		"Content-Id: <morgenblau-sample-image>",
		"https://remote.example.invalid/newsletter.png",
	} {
		if !strings.Contains(captured.form.Get("email"), want) {
			t.Errorf("email missing %q:\n%s", want, captured.form.Get("email"))
		}
	}
}

func TestSendNewsletterDeliversAnEmlFileThroughTheRealWebhook(t *testing.T) {
	client := newClient(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		postWebhook(client, request{body: string(body), timestamp: r.Header.Get("X-Capsule-Timestamp"), signature: r.Header.Get("X-Capsule-Signature")}, r.Header.Get("Content-Type")).AssertNoContent()
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)
	reader, address := newReader(t, client)
	eml := filepath.Join(t.TempDir(), "issue.eml")
	if err := os.WriteFile(eml, []byte(strings.ReplaceAll(issue(7), "RECIPIENT", address)), 0o600); err != nil {
		t.Fatal(err)
	}

	client.CommandArgs([]string{"newsletter:send", "--url", server.URL + "/webhooks/postshiba", "--to", address, "--eml", eml}).AssertSuccessful()

	client.AssertDatabaseHas("newsletter_messages", db.Values{"user_id": reader.ID, "title": "Issue 7"})
}

func TestSendNewsletterRefusesBadInputAndReportsARefusal(t *testing.T) {
	client := newClient(t)
	server, _ := webhookReceiver(t)

	client.CommandArgs([]string{"newsletter:send", "--url", server.URL + "/webhooks/postshiba"}).AssertFailed().AssertErrorOutputContains("--to is required")
	client.CommandArgs([]string{"newsletter:send", "--url", server.URL + "/webhooks/postshiba", "--to", "reader@news.example\r\nBcc: someone@example.com"}).AssertFailed().AssertErrorOutputContains("invalid --to address")
	client.CommandArgs([]string{"newsletter:send", "--url", server.URL + "/elsewhere", "--to", "reader@news.example"}).AssertFailed().AssertErrorOutputContains("400")

	setConfig(client, newsletters.Config{Domain: "news.example"})
	client.CommandArgs([]string{"newsletter:send", "--url", server.URL + "/webhooks/postshiba", "--to", "reader@news.example"}).AssertFailed().AssertErrorOutputContains("POSTSHIBA_WEBHOOK_SECRET")
}
