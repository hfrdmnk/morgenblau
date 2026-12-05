package newsletters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"fmt"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/queue"
	"go.laravel.com/str"
)

const (
	receiptReservationBytes = int64(64 << 20)
	receiptRetries          = 6
	stuckReceiptAge         = 10 * time.Minute
)

type ProcessReceipt struct {
	UserID    int64
	ReceiptID string
}

func (ProcessReceipt) JobName() string { return "newsletters.process-receipt" }

func (ProcessReceipt) JobOptions() queue.Options {
	backoff := make([]time.Duration, receiptRetries)
	for i := range backoff {
		backoff[i] = receiptBackoff(int64(i + 1))
	}
	return queue.Options{Tries: receiptRetries + 1, Backoff: backoff}
}

func (j ProcessReceipt) Handle(ctx context.Context) error {
	err := processReceipt(ctx, j.UserID, j.ReceiptID)
	if err == nil {
		return nil
	}
	if markErr := markReceiptFailed(ctx, j.UserID, j.ReceiptID, queue.AttemptOf(ctx).Number()); markErr != nil {
		laravel.Report(ctx, fmt.Errorf("newsletter receipt %s retry state update failed: %w", j.ReceiptID, markErr))
	}
	return fmt.Errorf("newsletter receipt %s processing failed: %w", j.ReceiptID, err)
}

func SweepReceipts(ctx context.Context) (int, error) {
	now := date.Now(ctx)
	type due struct {
		ID     string `db:"id"`
		UserID int64  `db:"user_id"`
	}
	receipts, err := db.Table("newsletter_receipts").
		WhereGroup(func(q *db.Query) *db.Query {
			return q.WhereGroup(func(q *db.Query) *db.Query {
				return q.WhereNull("next_attempt_at").WhereLt("created_at", now.Add(-stuckReceiptAge))
			}).OrWhereLe("next_attempt_at", now)
		}).
		Select("id", "user_id").OrderBy("created_at").Get[due](ctx)
	if err != nil {
		return 0, err
	}
	for _, receipt := range receipts {
		if _, err := queue.Dispatch(ctx, ProcessReceipt{UserID: receipt.UserID, ReceiptID: receipt.ID}); err != nil {
			return 0, err
		}
	}
	return len(receipts), nil
}

func acceptReceipts(ctx context.Context, envelopeFrom string, recipients []recipient, raw []byte) error {
	if len(recipients) == 0 || len(raw) == 0 {
		return ErrInvalid
	}
	seen := make(map[int64]struct{}, len(recipients))
	unique := make([]recipient, 0, len(recipients))
	for _, r := range recipients {
		if _, ok := seen[r.UserID]; ok {
			continue
		}
		seen[r.UserID] = struct{}{}
		unique = append(unique, r)
	}
	reservation := max(int64(len(raw)), receiptReservationBytes)
	cfg := configOf(ctx)
	now := date.Now(ctx)
	return db.Transaction(ctx, func(ctx context.Context) error {
		used, err := globalStorageBytes(ctx)
		if err != nil {
			return err
		}
		if exceedsStorageLimit(used, reservation*int64(len(unique)), cfg.globalStorageBytes()) {
			return ErrStorageQuota
		}
		for _, r := range unique {
			used, err := ownerStorageBytes(ctx, r.UserID)
			if err != nil {
				return err
			}
			if exceedsStorageLimit(used, reservation, cfg.ownerStorageBytes()) {
				return ErrStorageQuota
			}
		}
		for _, r := range unique {
			id := str.ULID()
			if _, err := insertOwned(ctx, "newsletter_receipts", r.UserID, db.Values{
				"id": id, "envelope_from": envelopeFrom, "recipient": r.Address, "recipient_local_part": r.LocalPart,
				"received_at": now, "raw_mime": raw, "reserved_bytes": reservation, "created_at": now,
			}); err != nil {
				return err
			}
			if _, err := queue.Dispatch(ctx, ProcessReceipt{UserID: r.UserID, ReceiptID: id}); err != nil {
				return err
			}
		}
		return nil
	})
}

type receiptRow struct {
	ID           string    `db:"id"`
	EnvelopeFrom string    `db:"envelope_from"`
	ReceivedAt   time.Time `db:"received_at"`
	RawMIME      []byte    `db:"raw_mime"`
	Attempts     int64     `db:"attempts"`
}

type sourceKeyRow struct {
	ID          string     `db:"id"`
	Status      string     `db:"status"`
	AcceptAfter *time.Time `db:"accept_after"`
}

func processReceipt(ctx context.Context, userID int64, receiptID string) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		receipt, err := owned("newsletter_receipts", userID).WhereEq("id", receiptID).SkipLocked().
			Select("id", "envelope_from", "received_at", "raw_mime", "attempts").First[receiptRow](ctx)
		if db.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		mail := fitNormalizedMail(parseMIME(receipt.RawMIME, receipt.EnvelopeFrom))
		source, err := sourceForMail(ctx, userID, mail, receipt.ReceivedAt)
		if err != nil {
			return err
		}
		if source.Status == SourceStopped || source.AcceptAfter != nil && receipt.ReceivedAt.Before(*source.AcceptAfter) {
			return deleteReceipt(ctx, userID, receipt.ID)
		}
		if err := storeMessage(ctx, userID, source.ID, receipt.ReceivedAt, mail); err != nil {
			return err
		}
		return deleteReceipt(ctx, userID, receipt.ID)
	})
}

func sourceForMail(ctx context.Context, userID int64, mail normalizedMail, receivedAt time.Time) (sourceKeyRow, error) {
	find := func() (sourceKeyRow, error) {
		return owned("newsletter_sources", userID).WhereEq("source_key", mail.SourceKey).
			Select("id", "status", "accept_after").First[sourceKeyRow](ctx)
	}
	source, err := find()
	if !db.IsNotFound(err) {
		return source, err
	}
	if _, err := insertOwned(ctx, "newsletter_sources", userID, db.Values{
		"id": str.ULID(), "source_key": mail.SourceKey, "identity_kind": mail.IdentityKind,
		"identity_value": optionalString(mail.IdentityValue), "title": mail.SourceTitle, "sender_name": mail.SenderName,
		"sender_address": mail.SenderAddress, "status": SourceActive, "first_received_at": receivedAt,
		"last_received_at": receivedAt, "created_at": receivedAt, "updated_at": receivedAt,
	}); err != nil {
		return sourceKeyRow{}, err
	}
	return find()
}

func storeMessage(ctx context.Context, userID int64, sourceID string, receivedAt time.Time, mail normalizedMail) error {
	id := str.ULID()
	now := date.Now(ctx)
	var attachments any
	if mail.AttachmentSummary != "" {
		attachments = db.NewJSON(jsontext.Value(mail.AttachmentSummary))
	}
	inserted, err := insertOwned(ctx, "newsletter_messages", userID, db.Values{
		"id": id, "source_id": sourceID, "slug": strings.ToLower(id), "dedupe_key": deliveryDedupeKey(mail),
		"message_id": optionalString(mail.MessageID), "title": optionalString(mail.Title), "sender_name": mail.SenderName,
		"sender_address": mail.SenderAddress, "sent_at": mail.SentAt, "received_at": receivedAt,
		"body_html_blocked": optionalString(mail.BodyHTMLBlocked), "body_html_remote": optionalString(mail.BodyHTMLRemote),
		"body_text": optionalString(mail.BodyText), "has_blocked_remote_images": mail.HasBlockedRemoteImages,
		"attachment_summary": attachments, "storage_bytes": normalizedStorageBytes(mail), "created_at": now, "updated_at": now,
	})
	if err != nil || inserted == 0 {
		return err
	}
	touch := db.Values{
		"sender_name":       db.Raw("coalesce(?, sender_name)", mail.SenderName),
		"first_received_at": db.Raw("coalesce(first_received_at, ?)", receivedAt),
		"last_received_at":  receivedAt,
		"updated_at":        receivedAt,
	}
	if mail.SenderAddress != "" {
		touch["sender_address"] = mail.SenderAddress
	}
	if url := optionalString(mail.UnsubscribeURL); url != nil {
		touch["unsubscribe_url"] = *url
	}
	if _, err := owned("newsletter_sources", userID).WhereEq("id", sourceID).Update(ctx, touch); err != nil {
		return err
	}
	assets := make([]db.Values, len(mail.Assets))
	for i, asset := range mail.Assets {
		assets[i] = db.Values{
			"token": asset.Token, "message_id": id, "content_id": asset.ContentID, "media_type": asset.MediaType,
			"data": asset.Data, "content_hash": asset.ContentHash, "created_at": now,
		}
	}
	_, err = insertOwned(ctx, "newsletter_inline_assets", userID, assets...)
	return err
}

func deleteReceipt(ctx context.Context, userID int64, id string) error {
	_, err := owned("newsletter_receipts", userID).WhereEq("id", id).Delete(ctx)
	return err
}

func markReceiptFailed(ctx context.Context, userID int64, id string, attempt int) error {
	attempts, err := owned("newsletter_receipts", userID).WhereEq("id", id).Value[int64](ctx, "attempts")
	if err != nil {
		return err
	}
	_, err = owned("newsletter_receipts", userID).WhereEq("id", id).Update(ctx, db.Values{
		"attempts": attempts + 1, "last_error": "processing failed", "next_attempt_at": date.Now(ctx).Add(sweepDelay(attempt)),
	})
	return err
}

func globalStorageBytes(ctx context.Context) (int64, error) {
	return db.SelectOne[int64](ctx, `select
		coalesce((select sum(reserved_bytes) from newsletter_receipts), 0) +
		coalesce((select sum(storage_bytes) from newsletter_messages), 0)`)
}

func ownerStorageBytes(ctx context.Context, userID int64) (int64, error) {
	receipts, err := owned("newsletter_receipts", userID).Sum[int64](ctx, "reserved_bytes")
	if err != nil {
		return 0, err
	}
	messages, err := owned("newsletter_messages", userID).Sum[int64](ctx, "storage_bytes")
	return receipts + messages, err
}

func deliveryDedupeKey(message normalizedMail) string {
	canonical := strings.Join([]string{
		strings.TrimSpace(message.MessageID), strings.TrimSpace(message.Title), strings.TrimSpace(message.SenderAddress),
		formatOptionalTime(message.SentAt), message.DedupeContentHash,
	}, "\n")
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func exceedsStorageLimit(used, added, limit int64) bool {
	return used < 0 || added < 0 || added > limit || used > limit-added
}

func normalizedStorageBytes(message normalizedMail) int64 {
	total := int64(len(message.SourceKey) + len(message.IdentityKind) + len(message.IdentityValue) + len(message.SourceTitle) +
		len(message.Title) + len(message.SenderAddress) + len(message.MessageID) +
		len(message.BodyHTMLBlocked) + len(message.BodyHTMLRemote) + len(message.BodyText) + len(message.AttachmentSummary))
	if message.SenderName != nil {
		total += int64(len(*message.SenderName))
	}
	for _, asset := range message.Assets {
		total += int64(len(asset.Data) + len(asset.ContentID) + len(asset.MediaType) + len(asset.ContentHash) + len(asset.Token))
	}
	return total
}

func fitNormalizedMail(message normalizedMail) normalizedMail {
	if normalizedStorageBytes(message) <= receiptReservationBytes {
		return message
	}
	const fallbackTextBytes = 1 << 20
	text := message.BodyText
	if len(text) > fallbackTextBytes {
		text = strings.ToValidUTF8(text[:fallbackTextBytes], "")
	}
	text = strings.TrimSpace(text)
	if text == "" {
		text = "This email was too large to render fully."
	}
	body := plainTextHTML(text)
	message.BodyText = text
	message.BodyHTMLBlocked = body
	message.BodyHTMLRemote = body
	message.HasBlockedRemoteImages = false
	message.Assets = nil
	message.AttachmentSummary = ""
	return message
}

func receiptBackoff(attempt int64) time.Duration {
	attempt = min(max(attempt, 1), receiptRetries)
	return time.Duration(1<<(attempt-1)) * time.Minute
}

func sweepDelay(attempt int) time.Duration {
	backoff := ProcessReceipt{}.JobOptions().Backoff
	delay := receiptBackoff(receiptRetries)
	for _, wait := range backoff[min(max(attempt, 1), receiptRetries+1)-1:] {
		delay += wait
	}
	return delay
}

func optionalString(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return &value
}

func formatOptionalTime(value *time.Time) string {
	if value == nil {
		return ""
	}
	return value.UTC().Format("2006-01-02T15:04:05.000000000Z07:00")
}
