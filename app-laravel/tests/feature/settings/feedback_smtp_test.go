package settings_test

import (
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"

	gosmtp "github.com/emersion/go-smtp"
	"go.laravel.com/laraveltest"

	"app/models"
	"app/tests"
)

type loopbackRelay struct {
	mu       sync.Mutex
	from     string
	to       []string
	messages []string
}

func (r *loopbackRelay) NewSession(*gosmtp.Conn) (gosmtp.Session, error) { return r, nil }
func (r *loopbackRelay) Reset()                                          {}
func (r *loopbackRelay) Logout() error                                   { return nil }

func (r *loopbackRelay) Mail(from string, _ *gosmtp.MailOptions) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.from = from
	return nil
}

func (r *loopbackRelay) Rcpt(to string, _ *gosmtp.RcptOptions) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.to = append(r.to, to)
	return nil
}

func (r *loopbackRelay) Data(body io.Reader) error {
	data, err := io.ReadAll(body)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.messages = append(r.messages, string(data))
	return err
}

func TestFeedbackGoesOutThroughTheSMTPMailer(t *testing.T) {
	relay := &loopbackRelay{}
	server := gosmtp.NewServer(relay)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve(ln) }()
	t.Cleanup(func() { _ = server.Close() })

	client := tests.New(t, laraveltest.Env(map[string]string{
		"APP_URL":           "https://app.example.com",
		"FEEDBACK_EMAIL":    feedbackOwner,
		"MAIL_MAILER":       "smtp",
		"MAIL_HOST":         "127.0.0.1",
		"MAIL_PORT":         strconv.Itoa(ln.Addr().(*net.TCPAddr).Port),
		"MAIL_FROM_ADDRESS": "feedback@notify.example.com",
	}))
	reader, _, _ := tests.SignIn(t, client, func(u *models.User) {
		handle := feedbackHandle
		u.Handle = &handle
	})

	sendFeedback(t, reader, feedbackForm{message: "The digest skipped Tuesday."}).AssertOK().AssertValid()

	relay.mu.Lock()
	defer relay.mu.Unlock()
	if len(relay.messages) != 1 {
		t.Fatalf("relay got %d messages, want 1", len(relay.messages))
	}
	if relay.from != "feedback@notify.example.com" || strings.Join(relay.to, ",") != feedbackOwner {
		t.Errorf("envelope = %q -> %v, want feedback@notify.example.com -> %s", relay.from, relay.to, feedbackOwner)
	}
	if !strings.Contains(relay.messages[0], "The digest skipped Tuesday.") {
		t.Errorf("message = %q, want the feedback text", relay.messages[0])
	}
}
