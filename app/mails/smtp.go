package mails

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/emersion/go-sasl"
	gosmtp "github.com/emersion/go-smtp"
	"go.laravel.com/mail"
)

const implicitTLSPort = 465

type SMTP struct {
	Host     string
	Port     int
	Username string
	Password string
	TLS      *tls.Config
	dial     func(ctx context.Context, addr string) (net.Conn, error)
}

func (s SMTP) Send(ctx context.Context, email *mail.Email) error {
	raw, err := email.MIME(ctx)
	if err != nil {
		return err
	}
	var recipients []string
	for _, list := range [][]mail.Address{email.To, email.CC, email.BCC} {
		for _, address := range list {
			recipients = append(recipients, address.Email)
		}
	}

	addr := net.JoinHostPort(s.Host, strconv.Itoa(s.Port))
	dial := s.dial
	if dial == nil {
		dialer := &net.Dialer{Timeout: 15 * time.Second}
		dial = func(ctx context.Context, addr string) (net.Conn, error) { return dialer.DialContext(ctx, "tcp", addr) }
	}
	conn, err := dial(ctx, addr)
	if err != nil {
		return fmt.Errorf("dial %s: %w", addr, err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	tlsConfig := s.TLS
	if tlsConfig == nil {
		tlsConfig = &tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12}
	}

	var c *gosmtp.Client
	switch {
	case s.Port == implicitTLSPort:
		c = gosmtp.NewClient(tls.Client(conn, tlsConfig))
	case isLoopback(s.Host):
		c = gosmtp.NewClient(conn)
	default:
		if c, err = gosmtp.NewClientStartTLS(conn, tlsConfig); err != nil {
			_ = conn.Close()
			return fmt.Errorf("starttls with %s: %w", addr, err)
		}
	}
	defer func() { _ = c.Close() }()

	if s.Username != "" {
		if err := c.Auth(sasl.NewPlainClient("", s.Username, s.Password)); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}
	if err := c.SendMail(email.From.Email, recipients, bytes.NewReader(raw)); err != nil {
		return fmt.Errorf("smtp send: %w", err)
	}
	return c.Quit()
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
