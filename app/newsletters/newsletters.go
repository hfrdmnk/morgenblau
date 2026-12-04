package newsletters

import (
	"context"
	"errors"
	"net/http"
	"strings"

	laravel "go.laravel.com"
)

var (
	ErrInvalid                = statusError{"invalid newsletter request", http.StatusUnprocessableEntity}
	ErrNotFound               = statusError{"newsletter item not found", http.StatusNotFound}
	ErrStorageQuota           = errors.New("newsletter storage quota reached")
	ErrUnavailable            = statusError{"newsletter delivery is unavailable", http.StatusNotFound}
	ErrUnsubscribeUnsupported = errors.New("newsletter offers no one-click unsubscribe")
)

type statusError struct {
	message string
	status  int
}

func (e statusError) Error() string   { return e.message }
func (e statusError) StatusCode() int { return e.status }

const (
	DefaultMaxMessageBytes    = int64(10 << 20)
	DefaultOwnerStorageBytes  = int64(256 << 20)
	DefaultGlobalStorageBytes = int64(768 << 20)
	LocalWebhookSecret        = "morgenblau-local-postshiba-secret"
)

type Config struct {
	Domain             string
	WebhookSecret      string
	MaxMessageBytes    int64
	OwnerStorageBytes  int64
	GlobalStorageBytes int64
	NewLocalPart       func() (string, error)
}

func (c Config) Enabled() bool {
	return c.Domain != "" && c.WebhookSecret != ""
}

func (c Config) domain() string {
	return strings.ToLower(strings.TrimSpace(c.Domain))
}

func (c Config) newLocalPart() (string, error) {
	if c.NewLocalPart == nil {
		return randomLocalPart()
	}
	return c.NewLocalPart()
}

func (c Config) maxMessageBytes() int64 {
	if c.MaxMessageBytes <= 0 {
		return DefaultMaxMessageBytes
	}
	return c.MaxMessageBytes
}

func (c Config) ownerStorageBytes() int64 {
	if c.OwnerStorageBytes <= 0 {
		return DefaultOwnerStorageBytes
	}
	return c.OwnerStorageBytes
}

func (c Config) globalStorageBytes() int64 {
	if c.GlobalStorageBytes <= 0 {
		return DefaultGlobalStorageBytes
	}
	return c.GlobalStorageBytes
}

type configured interface {
	NewsletterConfig() Config
}

func configOf(ctx context.Context) Config {
	return laravel.ServicesOf[configured](ctx).NewsletterConfig()
}
