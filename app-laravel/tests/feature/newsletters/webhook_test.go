package newsletters_test

import (
	"bytes"
	"encoding/hex"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/queuetest"
	"go.laravel.com/webtest"

	"app/models"
	"app/newsletters"
)

func TestPostShibaWebhookStoresTheRawMessageForEachKnownRecipient(t *testing.T) {
	for _, encoding := range []string{"urlencoded", "multipart"} {
		t.Run(encoding, func(t *testing.T) {
			client := newClient(t)
			queued := queuetest.New(client)
			alice, aliceAddress := newReader(t, client)
			bob, bobAddress := newReader(t, client)
			raw := "From: Example Publication <issues@example.com>\r\nSubject: Issue 1\r\nContent-Type: text/plain\r\n\r\nBody with + & = %41 and\r\nCRLF lines\r\n"
			form := url.Values{
				"email":    {raw},
				"envelope": {`{"rcpt_to":["` + strings.ToUpper(aliceAddress) + `","unknown@news.example","` + bobAddress + `"],"mail_from":"bounce@example.com"}`},
				"subject":  {"Issue 1"},
			}
			body, contentType := form.Encode(), "application/x-www-form-urlencoded"
			if encoding == "multipart" {
				body, contentType = multipartBody(t, form)
			}

			postWebhook(client, signed(body, client.Now(), testSecret), contentType).AssertNoContent()

			receipts, err := db.Table("newsletter_receipts").OrderBy("recipient").Get[models.NewsletterReceipt](client.Context())
			if err != nil {
				t.Fatal(err)
			}
			if len(receipts) != 2 {
				t.Fatalf("receipts = %d, want one per known recipient", len(receipts))
			}
			owners := map[string]int64{aliceAddress: alice.ID, bobAddress: bob.ID}
			for _, receipt := range receipts {
				if !bytes.Equal(receipt.RawMIME, []byte(raw)) || receipt.EnvelopeFrom != "bounce@example.com" || owners[receipt.Recipient] != receipt.UserID {
					t.Fatalf("receipt = %+v, want the email field byte for byte for its owner", receipt)
				}
			}
			queued.AssertPushedTimes[newsletters.ProcessReceipt](2)
		})
	}
}

func TestPostShibaWebhookDeliveryBecomesAMessageThroughTheQueuedJob(t *testing.T) {
	client := newClient(t)
	reader, address := newReader(t, client)
	form := url.Values{"email": {"From: Example Weekly <hello@example.com>\r\nSubject: Issue 1\r\nContent-Type: text/plain\r\n\r\nHello.\r\n"}, "envelope": {`{"rcpt_to":["` + address + `"],"mail_from":"bounce@example.com"}`}}

	postWebhook(client, signed(form.Encode(), client.Now(), testSecret), "").AssertNoContent()

	client.AssertDatabaseCount("newsletter_receipts", 0)
	client.AssertDatabaseHas("newsletter_messages", db.Values{"user_id": reader.ID, "title": "Issue 1"})
}

func TestPostShibaWebhookRefusesUnsignedStaleAndTamperedRequests(t *testing.T) {
	client := newClient(t)
	_, address := newReader(t, client)
	body := url.Values{"email": {"From: issues@example.com\r\n\r\nBody\r\n"}, "envelope": {`{"rcpt_to":["` + address + `"],"mail_from":"bounce@example.com"}`}}.Encode()
	now := client.Now()
	for _, tc := range []struct {
		name   string
		at     time.Time
		secret string
		mutate func(*request)
	}{
		{"unsigned", now, testSecret, func(r *request) { r.timestamp, r.signature = "", "" }},
		{"other secret", now, "another-secret", nil},
		{"signature without timestamp", now, testSecret, func(r *request) { r.timestamp = "" }},
		{"signature for another timestamp", now, testSecret, func(r *request) { r.timestamp = strconv.FormatInt(now.Unix()+1, 10) }},
		{"tampered body", now, testSecret, func(r *request) { r.body += "&x=1" }},
		{"six minutes old", now.Add(-6 * time.Minute), testSecret, nil},
		{"six minutes ahead", now.Add(6 * time.Minute), testSecret, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := signed(body, tc.at, tc.secret)
			if tc.mutate != nil {
				tc.mutate(&req)
			}
			postWebhook(client, req, "").AssertUnauthorized()
		})
	}
	client.AssertDatabaseCount("newsletter_receipts", 0)
	client.AssertDatabaseCount("newsletter_messages", 0)
	postWebhook(client, signed(body, now.Add(-4*time.Minute), testSecret), "").AssertNoContent()
}

func TestPostShibaWebhookAcknowledgesMailForUnknownAddressesWithoutStoringIt(t *testing.T) {
	client := newClient(t)
	form := url.Values{"email": {"From: issues@example.com\r\n\r\nBody\r\n"}, "envelope": {`{"rcpt_to":["unknown@news.example","someone@other.example"],"mail_from":"bounce@example.com"}`}}
	postWebhook(client, signed(form.Encode(), client.Now(), testSecret), "").AssertNoContent()
	client.AssertDatabaseCount("newsletter_receipts", 0)
}

func TestPostShibaWebhookRejectsMalformedAndOversizedMessages(t *testing.T) {
	client := newClient(t)
	setMaxMessageBytes(client, maxBytes)
	_, address := newReader(t, client)
	queuetest.New(client)
	envelope := `{"rcpt_to":["` + address + `"],"mail_from":"bounce@example.com"}`
	for _, tc := range []struct {
		name   string
		form   url.Values
		status int
	}{
		{"no raw message", url.Values{"envelope": {envelope}, "text": {"Body"}}, http.StatusBadRequest},
		{"no envelope", url.Values{"email": {"From: issues@example.com\r\n\r\nBody\r\n"}}, http.StatusBadRequest},
		{"message over the limit", url.Values{"email": {strings.Repeat("a", maxBytes+1)}, "envelope": {envelope}}, http.StatusRequestEntityTooLarge},
		{"body over the limit", url.Values{"email": {"From: issues@example.com\r\n\r\nBody\r\n"}, "envelope": {envelope}, "html": {strings.Repeat("a", 4*maxBytes)}}, http.StatusRequestEntityTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			postWebhook(client, signed(tc.form.Encode(), client.Now(), testSecret), "").AssertStatus(tc.status)
		})
	}
	client.AssertDatabaseCount("newsletter_receipts", 0)
	exact := url.Values{"email": {strings.Repeat("a", maxBytes)}, "envelope": {envelope}}
	postWebhook(client, signed(exact.Encode(), client.Now(), testSecret), "").AssertNoContent()
	postWebhook(client, signed(exact.Encode(), client.Now(), testSecret), "text/plain").AssertUnsupportedMediaType()
}

func TestPostShibaWebhookAcceptsASingleRecipientAddress(t *testing.T) {
	client := newClient(t)
	queuetest.New(client)
	reader, address := newReader(t, client)
	form := url.Values{"email": {"From: issues@example.com\r\n\r\nBody\r\n"}, "envelope": {`{"rcpt_to":"` + address + `","mail_from":"bounce@example.com","plus_tag":null}`}}
	postWebhook(client, signed(form.Encode(), client.Now(), testSecret), "").AssertNoContent()
	client.AssertDatabaseHas("newsletter_receipts", db.Values{"user_id": reader.ID, "recipient": address})
}

func TestPostShibaWebhookAsksForARetryWhenTheReceiptCannotCommit(t *testing.T) {
	client := newClient(t)
	_, address := newReader(t, client)
	refuseInserts(t, client, "newsletter_receipts")
	form := url.Values{"email": {"From: issues@example.com\r\n\r\nBody\r\n"}, "envelope": {`{"rcpt_to":["` + address + `"],"mail_from":"bounce@example.com"}`}}
	postWebhook(client, signed(form.Encode(), client.Now(), testSecret), "").AssertServiceUnavailable()
}

func TestPostShibaWebhookIsOffWithoutASecret(t *testing.T) {
	client := newClient(t)
	_, address := newReader(t, client)
	setConfig(client, newsletters.Config{Domain: "news.example"})
	form := url.Values{"email": {"From: issues@example.com\r\n\r\nBody\r\n"}, "envelope": {`{"rcpt_to":["` + address + `"],"mail_from":"bounce@example.com"}`}}
	postWebhook(client, signed(form.Encode(), client.Now(), ""), "").AssertNotFound()
	client.AssertDatabaseCount("newsletter_receipts", 0)
}

const maxBytes = 4 << 10

type request struct {
	body, timestamp, signature string
}

func signed(body string, at time.Time, secret string) request {
	timestamp := strconv.FormatInt(at.Unix(), 10)
	return request{body: body, timestamp: timestamp, signature: "sha256=" + hex.EncodeToString(newsletters.Sign(secret, timestamp, []byte(body)))}
}

func postWebhook(client *laraveltest.Client, req request, contentType string) *webtest.Response {
	if contentType == "" {
		contentType = "application/x-www-form-urlencoded"
	}
	sender := client
	if req.timestamp != "" {
		sender = sender.WithHeader("X-Capsule-Timestamp", req.timestamp)
	}
	if req.signature != "" {
		sender = sender.WithHeader("X-Capsule-Signature", req.signature)
	}
	return sender.PostBody("/webhooks/postshiba", contentType, []byte(req.body))
}

func multipartBody(t *testing.T, form url.Values) (string, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	file, err := w.CreateFormFile("attachment1", "issue.png")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = file.Write([]byte("\x89PNG\r\n\x1a\n"))
	for _, name := range []string{"email", "envelope", "subject"} {
		if err := w.WriteField(name, form.Get(name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String(), w.FormDataContentType()
}
