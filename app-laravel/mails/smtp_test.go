package mails

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"io"
	"math/big"
	"mime"
	"mime/multipart"
	"net"
	netmail "net/mail"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emersion/go-sasl"
	gosmtp "github.com/emersion/go-smtp"
	"go.laravel.com/mail"
)

type received struct {
	user, pass string
	from       string
	to         []string
	data       []byte
}

type relay struct {
	mu   sync.Mutex
	msgs []received
	tls  bool
}

func (r *relay) NewSession(c *gosmtp.Conn) (gosmtp.Session, error) {
	return &relaySession{relay: r, conn: c}, nil
}

type relaySession struct {
	relay *relay
	conn  *gosmtp.Conn
	cur   received
}

func (s *relaySession) AuthMechanisms() []string { return []string{sasl.Plain} }

func (s *relaySession) Auth(string) (sasl.Server, error) {
	return sasl.NewPlainServer(func(_, user, pass string) error {
		if user != "relay-user" || pass != "relay-pass" {
			return errors.New("bad credentials")
		}
		s.cur.user, s.cur.pass = user, pass
		return nil
	}), nil
}

func (s *relaySession) Mail(from string, _ *gosmtp.MailOptions) error {
	if s.cur.user == "" {
		return gosmtp.ErrAuthRequired
	}
	s.cur.from = from
	return nil
}

func (s *relaySession) Rcpt(to string, _ *gosmtp.RcptOptions) error {
	s.cur.to = append(s.cur.to, to)
	return nil
}

func (s *relaySession) Data(r io.Reader) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	s.cur.data = data
	s.relay.mu.Lock()
	s.relay.msgs = append(s.relay.msgs, s.cur)
	_, isTLS := s.conn.TLSConnectionState()
	s.relay.tls = s.relay.tls || isTLS
	s.relay.mu.Unlock()
	return nil
}

func (s *relaySession) Reset()        {}
func (s *relaySession) Logout() error { return nil }

func startRelay(t *testing.T) (*relay, SMTP, string) {
	t.Helper()
	cert, pool := selfSigned(t)
	r := &relay{}
	srv := gosmtp.NewServer(r)
	srv.Domain = "relay.example.com"
	srv.TLSConfig = &tls.Config{Certificates: []tls.Certificate{cert}}
	srv.AllowInsecureAuth = false
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return r, SMTP{
		Host:     "relay.example.com",
		Port:     ln.Addr().(*net.TCPAddr).Port,
		Username: "relay-user",
		Password: "relay-pass",
		TLS:      &tls.Config{RootCAs: pool, ServerName: "relay.example.com"},
	}, ln.Addr().String()
}

func toRemoteRelay(s SMTP, addr string) SMTP {
	s.dial = func(ctx context.Context, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}
	return s
}

func feedbackEmail() *mail.Email {
	return &mail.Email{
		ID:      "0190a5f0-0000-7000-8000-000000000001",
		From:    mail.Addr("feedback@notify.example.com", "Morgenblau"),
		To:      []mail.Address{mail.Addr("owner@example.com")},
		BCC:     []mail.Address{mail.Addr("archive@example.com")},
		Subject: "Feedback from @reader.example: Grüße\r\nBcc: victim@example.com",
		Text:    "The digest skipped Tuesday.\n\nPage: /digest",
		Attachments: []mail.Attachment{
			mail.AttachData([]byte("\x89PNG\r\n\x1a\nnot-really-a-png"), "screen.png"),
		},
	}
}

func selfSigned(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "relay.example.com"},
		DNSNames:     []string{"relay.example.com"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, pool
}

func TestSMTPDeliversTheRenderedEmailOverSTARTTLSWithAuth(t *testing.T) {
	r, transport, addr := startRelay(t)

	if err := toRemoteRelay(transport, addr).Send(context.Background(), feedbackEmail()); err != nil {
		t.Fatalf("Send: %v", err)
	}

	if len(r.msgs) != 1 {
		t.Fatalf("relay got %d messages, want 1", len(r.msgs))
	}
	got := r.msgs[0]
	if !r.tls {
		t.Error("message was not sent over TLS")
	}
	if got.user != "relay-user" {
		t.Errorf("authenticated as %q, want relay-user", got.user)
	}
	if got.from != "feedback@notify.example.com" || strings.Join(got.to, ",") != "owner@example.com,archive@example.com" {
		t.Errorf("envelope = %q -> %v, want feedback@notify.example.com -> [owner@example.com archive@example.com]", got.from, got.to)
	}
	parsed, err := netmail.ReadMessage(bytes.NewReader(got.data))
	if err != nil {
		t.Fatalf("parse message: %v", err)
	}
	if bcc := parsed.Header.Get("Bcc"); bcc != "" {
		t.Errorf("message carries a Bcc header: %q", bcc)
	}
	from, err := parsed.Header.AddressList("From")
	if err != nil || len(from) != 1 || from[0].Address != "feedback@notify.example.com" || from[0].Name != "Morgenblau" {
		t.Errorf("From = %v (%v)", from, err)
	}
	mediaType, params, err := mime.ParseMediaType(parsed.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/mixed" {
		t.Fatalf("Content-Type = %q (%v), want multipart/mixed", mediaType, err)
	}
	parts := multipart.NewReader(parsed.Body, params["boundary"])
	var names []string
	for {
		part, err := parts.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, part.FileName())
	}
	if strings.Join(names, ",") != ",screen.png" {
		t.Errorf("parts = %q, want the text body then screen.png", names)
	}
}

func TestSMTPRefusesARelayWithoutTLS(t *testing.T) {
	r := &relay{}
	srv := gosmtp.NewServer(r)
	srv.AllowInsecureAuth = true
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	transport := SMTP{Host: "relay.example.com", Port: ln.Addr().(*net.TCPAddr).Port, Username: "relay-user", Password: "relay-pass"}
	if err := toRemoteRelay(transport, ln.Addr().String()).Send(context.Background(), feedbackEmail()); err == nil {
		t.Fatal("Send succeeded without TLS, want an error")
	}
	if len(r.msgs) != 0 {
		t.Errorf("relay received %d messages over plaintext", len(r.msgs))
	}
}
