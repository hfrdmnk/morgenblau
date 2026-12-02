package newsletters

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
)

var newLocalPart = randomLocalPart

func Address(ctx context.Context, userID int64) (string, error) {
	cfg := configOf(ctx)
	if !cfg.Enabled() {
		return "", ErrUnavailable
	}
	localPart, err := owned("newsletter_addresses", userID).Value[string](ctx, "local_part")
	if db.IsNotFound(err) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return localPart + "@" + cfg.domain(), nil
}

func ProvisionAddress(ctx context.Context, userID int64) (string, error) {
	if !configOf(ctx).Enabled() {
		return "", ErrUnavailable
	}
	for {
		address, err := Address(ctx, userID)
		if !errors.Is(err, ErrNotFound) {
			return address, err
		}
		localPart, err := newLocalPart()
		if err != nil {
			return "", fmt.Errorf("generate newsletter address: %w", err)
		}
		now := date.Now(ctx)
		if _, err := insertOwned(ctx, "newsletter_addresses", userID, db.Values{"local_part": localPart, "created_at": now, "updated_at": now}); err != nil {
			return "", err
		}
	}
}

type recipient struct {
	UserID    int64
	Address   string
	LocalPart string
}

func recipientFor(ctx context.Context, address string) (recipient, error) {
	domain := configOf(ctx).domain()
	local, host, ok := strings.Cut(strings.TrimSpace(address), "@")
	if !ok || local == "" || strings.Contains(host, "@") || !strings.EqualFold(host, domain) {
		return recipient{}, ErrNotFound
	}
	local = strings.ToLower(local)
	userID, err := db.Table("newsletter_addresses").WhereEq("local_part", local).Value[int64](ctx, "user_id")
	if db.IsNotFound(err) {
		return recipient{}, ErrNotFound
	}
	if err != nil {
		return recipient{}, err
	}
	return recipient{UserID: userID, Address: local + "@" + domain, LocalPart: local}, nil
}
