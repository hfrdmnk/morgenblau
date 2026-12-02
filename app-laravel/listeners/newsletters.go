package listeners

import (
	"context"
	"errors"
	"log/slog"

	"app/events"
	"app/newsletters"
)

func ProvisionNewsletterAddress(ctx context.Context, e events.ReaderEntered) error {
	_, err := newsletters.ProvisionAddress(ctx, e.UserID)
	if err != nil && !errors.Is(err, newsletters.ErrUnavailable) {
		slog.WarnContext(ctx, "newsletter address provisioning failed", "user_id", e.UserID, "err", err)
	}
	return nil
}
