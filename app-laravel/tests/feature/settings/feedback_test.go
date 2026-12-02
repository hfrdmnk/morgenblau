package settings_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bluesky-social/indigo/atproto/identity"
	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/webtest"

	"app/mails"
	"app/models"
	"app/profiles"
	"app/services"
	"app/tests"
)

const (
	feedbackOwner  = "owner@example.com"
	feedbackHandle = "reader.example"
	feedbackAgent  = "Mozilla/5.0 (Example Browser)"
)

var (
	pngBytes  = append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR"), bytes.Repeat([]byte{0}, 64)...)
	jpegBytes = append([]byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00"), bytes.Repeat([]byte{0}, 64)...)
)

type feedbackImage struct {
	name string
	data []byte
}

type feedbackForm struct {
	message string
	context any
	images  []feedbackImage
}

type feedbackEnv struct {
	client *laraveltest.Client
	reader *laraveltest.Client
	user   models.User
	pds    *tests.PDS
	emails *mailtest.Fake
}

func feedbackReady(t *testing.T, env map[string]string) feedbackEnv {
	t.Helper()
	settings := map[string]string{"APP_URL": "https://app.example.com", "FEEDBACK_EMAIL": feedbackOwner}
	for key, value := range env {
		settings[key] = value
	}
	client := tests.New(t, laraveltest.Env(settings))
	emails := mailtest.New(client)
	reader, user, pds := tests.SignIn(t, client, func(u *models.User) {
		handle := feedbackHandle
		u.Handle = &handle
	})
	return feedbackEnv{client: client, reader: reader, user: user, pds: pds, emails: emails}
}

func sendFeedback(t *testing.T, reader *laraveltest.Client, form feedbackForm) *webtest.Response {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("message", form.message)
	if form.context != nil {
		raw, ok := form.context.(string)
		if !ok {
			encoded, err := json.Marshal(form.context)
			if err != nil {
				t.Fatal(err)
			}
			raw = string(encoded)
		}
		_ = w.WriteField("context", raw)
	}
	for i, img := range form.images {
		part, err := w.CreateFormFile(fmt.Sprintf("images[%d]", i), img.name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = part.Write(img.data)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	version := reader.WithoutRedirects().WithHeader("X-Inertia", "true").Get("/settings/general").Header.Get("X-Inertia-Version")
	request := httptest.NewRequest(http.MethodPost, "http://localhost/feedback", &body)
	request.Header.Set("Content-Type", w.FormDataContentType())
	request.Header.Set("Accept", "text/html, application/xhtml+xml")
	request.Header.Set("X-Inertia", "true")
	request.Header.Set("X-Inertia-Version", version)
	request.Header.Set("Referer", "http://localhost/settings/general")
	request.Header.Set("User-Agent", feedbackAgent)
	return reader.Do(request)
}

func onlyEmail(t *testing.T, emails *mailtest.Fake) (mails.Feedback, *mail.Email) {
	t.Helper()
	sent := emails.Sent[mails.Feedback]()
	if len(sent) != 1 {
		t.Fatalf("sent %d feedback emails, want 1", len(sent))
	}
	return sent[0].Mailable, sent[0].Email
}

func TestFeedbackMailsTheMessageWithAccountBrowserContextAndImages(t *testing.T) {
	env := feedbackReady(t, nil)
	env.pds.Put("app.bsky.actor.profile", "self", map[string]any{"$type": "app.bsky.actor.profile", "displayName": "Example Reader"})

	sendFeedback(t, env.reader, feedbackForm{
		message: "  The digest skipped Tuesday.\r\nIt showed Monday twice.  ",
		context: [][2]string{{"Page", "https://app.example.com/?date=2026-11-10"}, {"Viewport", "390 × 844 @3x"}},
		images:  []feedbackImage{{"screenshot.png", pngBytes}, {"photo.jpg", jpegBytes}},
	}).AssertOK().AssertInertia("Settings/General").AssertValid()

	_, email := onlyEmail(t, env.emails)
	if !email.HasTo(feedbackOwner) {
		t.Errorf("To = %v, want %s", email.To, feedbackOwner)
	}
	if email.Subject != "Feedback from @reader.example: The digest skipped Tuesday." {
		t.Errorf("Subject = %q", email.Subject)
	}
	want := "The digest skipped Tuesday.\nIt showed Monday twice.\n" +
		"\nAccount\n" +
		"Handle: @reader.example\n" +
		"Name: Example Reader\n" +
		"DID: " + env.user.DID + "\n" +
		"Profile: https://bsky.app/profile/" + env.user.DID + "\n" +
		"\nBrowser\n" +
		"Page: https://app.example.com/?date=2026-11-10\n" +
		"Viewport: 390 × 844 @3x\n" +
		"User agent: " + feedbackAgent + "\n" +
		"\nServer\n" +
		"Received: "
	if !strings.HasPrefix(email.Text, want) {
		t.Errorf("Text =\n%s\nwant prefix\n%s", email.Text, want)
	}
	if !strings.HasSuffix(email.Text, " UTC\n") {
		t.Errorf("Text should end with the UTC receipt time:\n%s", email.Text)
	}
	if len(email.Attachments) != 2 {
		t.Fatalf("attachments = %d, want 2", len(email.Attachments))
	}
	for i, wantImage := range []struct {
		name, contentType string
		data              []byte
	}{{"screenshot.png", "image/png", pngBytes}, {"photo.jpg", "image/jpeg", jpegBytes}} {
		got := email.Attachments[i]
		data, err := got.Read(env.client.Context())
		if err != nil {
			t.Fatal(err)
		}
		if got.Name() != wantImage.name || got.ContentType() != wantImage.contentType || !bytes.Equal(data, wantImage.data) {
			t.Errorf("attachment %d = %s %s (%d bytes), want %s %s", i, got.Name(), got.ContentType(), len(data), wantImage.name, wantImage.contentType)
		}
	}
}

func TestFeedbackTrimsTheSubjectAndTheBrowserContext(t *testing.T) {
	env := feedbackReady(t, nil)
	context := [][2]string{{"Line\n  breaks\tcollapse", strings.Repeat("v", 600)}, {strings.Repeat("k", 50), "short"}}
	for i := range 45 {
		context = append(context, [2]string{fmt.Sprintf("Row %d", i), "x"})
	}

	sendFeedback(t, env.reader, feedbackForm{
		message: strings.Repeat("s", 70) + "\nsecond line",
		context: context,
	}).AssertOK().AssertValid()

	_, email := onlyEmail(t, env.emails)
	if want := "Feedback from @reader.example: " + strings.Repeat("s", 59) + "…"; email.Subject != want {
		t.Errorf("Subject = %q, want %q", email.Subject, want)
	}
	browser := between(email.Text, "\nBrowser\n", "\nServer\n")
	rows := strings.Split(strings.TrimSuffix(browser, "\n"), "\n")
	if len(rows) != 41 {
		t.Fatalf("browser rows = %d, want 40 context rows and the user agent:\n%s", len(rows), browser)
	}
	if want := "Line breaks collapse: " + strings.Repeat("v", 499) + "…"; rows[0] != want {
		t.Errorf("first row = %q, want %q", rows[0], want)
	}
	if want := strings.Repeat("k", 39) + "…: short"; rows[1] != want {
		t.Errorf("second row = %q, want %q", rows[1], want)
	}
	if rows[39] != "Row 37: x" || rows[40] != "User agent: "+feedbackAgent {
		t.Errorf("last rows = %q, %q", rows[39], rows[40])
	}
}

type unreachableDirectory struct{}

func (unreachableDirectory) LookupDID(context.Context, syntax.DID) (*identity.Identity, error) {
	return nil, errors.New("directory down")
}

func TestFeedbackSendsWithTheDIDWhenTheProfileIsUnavailable(t *testing.T) {
	env := feedbackReady(t, nil)
	services.From(env.client.Context()).Profiles = profiles.New(unreachableDirectory{}, profiles.PDSFetcher{})

	submit(t, env.reader, "/feedback", map[string]any{"message": "Hello", "context": "[]"}).AssertOK().AssertValid()

	_, email := onlyEmail(t, env.emails)
	if want := "Feedback from " + env.user.DID + ": Hello"; email.Subject != want {
		t.Errorf("Subject = %q, want %q", email.Subject, want)
	}
	if want := "Hello\n\nAccount\nDID: " + env.user.DID + "\n"; !strings.HasPrefix(email.Text, want) {
		t.Errorf("Text =\n%s\nwant prefix\n%s", email.Text, want)
	}
}

func TestFeedbackRejectsWhatItCannotSend(t *testing.T) {
	half := append(append([]byte{}, pngBytes...), make([]byte, 6<<20)...)
	sixImages := make([]feedbackImage, 6)
	for i := range sixImages {
		sixImages[i] = feedbackImage{"shot.png", pngBytes}
	}
	cases := map[string]struct {
		form           feedbackForm
		field, message string
	}{
		"blank message":     {feedbackForm{message: "  \n "}, "message", "Write a message."},
		"message too long":  {feedbackForm{message: strings.Repeat("a", 5001)}, "message", "Keep your message under 5000 characters."},
		"not an image":      {feedbackForm{message: "Hi", images: []feedbackImage{{"notes.png", []byte("plain text pretending")}}}, "images", "Attach images as PNG, JPEG, GIF or WebP."},
		"too many images":   {feedbackForm{message: "Hi", images: sixImages}, "images", "Attach up to 5 images."},
		"images too large":  {feedbackForm{message: "Hi", images: []feedbackImage{{"a.png", half}, {"b.png", half}}}, "images", "Images can add up to 12 MB."},
		"malformed context": {feedbackForm{message: "Hi", context: "{not json"}, "context", "The browser details are malformed."},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			env := feedbackReady(t, nil)
			sendFeedback(t, env.reader, tc.form).AssertOK().AssertInvalidMessage(tc.field, tc.message)
			env.emails.AssertNothingSent()
		})
	}
}

func TestFeedbackReportsAnUnconfiguredServer(t *testing.T) {
	env := feedbackReady(t, map[string]string{"FEEDBACK_EMAIL": ""})

	sendFeedback(t, env.reader, feedbackForm{message: "Hi"}).AssertOK().AssertInvalidMessage("unavailable", "Feedback isn’t set up on this server.")
	env.emails.AssertNothingSent()
}

func TestFeedbackReportsAFailedSend(t *testing.T) {
	env := feedbackReady(t, nil)
	services.From(env.client.Context()).FeedbackTo = "not an address"

	sendFeedback(t, env.reader, feedbackForm{message: "Hi"}).AssertOK().AssertInvalidMessage("upstream_error", "Couldn’t send your feedback. Try again in a moment.")
	env.emails.AssertNothingSent()
}

func TestFeedbackLimitsEachReaderToTenAnHour(t *testing.T) {
	env := feedbackReady(t, nil)
	for range 10 {
		sendFeedback(t, env.reader, feedbackForm{message: "Hi"}).AssertOK().AssertValid()
	}

	sendFeedback(t, env.reader, feedbackForm{message: "Hi"}).AssertOK().AssertInvalidMessage("rate_limited", "You’ve sent a lot of feedback this hour. Try again later.")
	env.emails.AssertSentTimes[mails.Feedback](10)
}

func TestGuestsCannotSendFeedback(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"FEEDBACK_EMAIL": feedbackOwner}))
	emails := mailtest.New(client)

	client.WithoutRedirects().Post("/feedback", nil).AssertRedirect("/login")
	emails.AssertNothingSent()
}

func between(text, start, end string) string {
	_, after, _ := strings.Cut(text, start)
	before, _, _ := strings.Cut(after, end)
	return before
}
