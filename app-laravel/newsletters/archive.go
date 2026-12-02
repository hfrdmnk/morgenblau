package newsletters

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"go.laravel.com/db"
)

var ArchiveTables = []string{
	"newsletter_addresses", "newsletter_sources", "newsletter_messages",
	"newsletter_inline_assets", "newsletter_saves", "newsletter_receipts",
}

type ArchiveImport struct {
	Table   string
	Read    int
	Written int
	Skipped map[string]int
}

const alreadyImported = "a row with this key is already in Postgres"

func archiveRows[T any](ctx context.Context, archive *db.DB, query string) ([]T, error) {
	return db.Select[T](archive.Context(ctx), query)
}

type archiveTimes struct {
	err error
}

func (a *archiveTimes) at(column, raw string) time.Time {
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil && a.err == nil {
		a.err = fmt.Errorf("%s %q is not a timestamp app/ wrote", column, raw)
	}
	return parsed.UTC()
}

func (a *archiveTimes) maybeAt(column string, raw *string) *time.Time {
	if raw == nil || *raw == "" {
		return nil
	}
	parsed := a.at(column, *raw)
	return &parsed
}

func (a *archiveTimes) document(column string, raw *string) *db.JSON[json.RawMessage] {
	if raw == nil || *raw == "" {
		return nil
	}
	if !json.Valid([]byte(*raw)) && a.err == nil {
		a.err = fmt.Errorf("%s %q is not JSON", column, *raw)
	}
	document := db.NewJSON(json.RawMessage(*raw))
	return &document
}

func (a *archiveTimes) tags(column, raw string) db.JSON[[]string] {
	tags := []string{}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &tags); err != nil && a.err == nil {
			a.err = fmt.Errorf("%s %q is not a JSON list of tags", column, raw)
		}
	}
	if tags == nil {
		tags = []string{}
	}
	return db.NewJSON(tags)
}

func ArchiveOwners(ctx context.Context, archive *db.DB) (map[string]time.Time, error) {
	type address struct {
		DID       string `db:"did"`
		CreatedAt string
	}
	addresses, err := archiveRows[address](ctx, archive, "select did, created_at from newsletter_addresses")
	if err != nil {
		return nil, err
	}
	owners := make(map[string]time.Time, len(addresses))
	for _, a := range addresses {
		var times archiveTimes
		owners[a.DID] = times.at("newsletter_addresses.created_at", a.CreatedAt)
		if times.err != nil {
			return nil, times.err
		}
	}
	return owners, nil
}

type archiveRow struct {
	owner  string
	key    string
	values db.Values
}

type archiveInsert func(ctx context.Context, userID int64, values db.Values) (int64, error)

func ImportArchive(ctx context.Context, archive *db.DB, readers map[string]int64) ([]ArchiveImport, error) {
	var report []ArchiveImport
	for _, step := range []struct {
		table  string
		read   func(context.Context, *db.DB) ([]archiveRow, error)
		insert archiveInsert
	}{
		{"newsletter_addresses", archivedAddresses, func(ctx context.Context, userID int64, values db.Values) (int64, error) {
			return insertOwned(ctx, "newsletter_addresses", userID, values)
		}},
		{"newsletter_sources", archivedSources, func(ctx context.Context, userID int64, values db.Values) (int64, error) {
			return insertOwned(ctx, "newsletter_sources", userID, values)
		}},
		{"newsletter_messages", archivedMessages, func(ctx context.Context, userID int64, values db.Values) (int64, error) {
			return insertOwned(ctx, "newsletter_messages", userID, values)
		}},
		{"newsletter_inline_assets", archivedAssets, func(ctx context.Context, userID int64, values db.Values) (int64, error) {
			return insertOwned(ctx, "newsletter_inline_assets", userID, values)
		}},
		{"newsletter_saves", archivedSaves, func(ctx context.Context, userID int64, values db.Values) (int64, error) {
			return insertOwned(ctx, "newsletter_saves", userID, values)
		}},
		{"newsletter_receipts", archivedReceipts, func(ctx context.Context, userID int64, values db.Values) (int64, error) {
			return insertOwned(ctx, "newsletter_receipts", userID, values)
		}},
	} {
		rows, err := step.read(ctx, archive)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", step.table, err)
		}
		imported, err := insertArchived(ctx, step.table, step.insert, readers, rows, nil)
		if err != nil {
			return nil, err
		}
		report = append(report, imported)
	}
	opens, skipped, err := archivedOpens(ctx, archive)
	if err != nil {
		return nil, fmt.Errorf("entry_opens: %w", err)
	}
	imported, err := insertArchived(ctx, "entry_opens (newsletter)", func(ctx context.Context, userID int64, values db.Values) (int64, error) {
		return insertOwned(ctx, "entry_opens", userID, values)
	}, readers, opens, skipped)
	if err != nil {
		return nil, err
	}
	return append(report, imported), nil
}

func insertArchived(ctx context.Context, table string, insert archiveInsert, readers map[string]int64, rows []archiveRow, skipped map[string]int) (ArchiveImport, error) {
	imported := ArchiveImport{Table: table, Read: len(rows), Skipped: skipped}
	for _, n := range skipped {
		imported.Read += n
	}
	for _, row := range rows {
		userID, ok := readers[row.owner]
		if !ok {
			return imported, fmt.Errorf("%s %s: no reader for %s", table, row.key, row.owner)
		}
		inserted, err := insert(ctx, userID, row.values)
		if err != nil {
			return imported, fmt.Errorf("%s %s: %w", table, row.key, err)
		}
		if inserted == 0 {
			if imported.Skipped == nil {
				imported.Skipped = map[string]int{}
			}
			imported.Skipped[alreadyImported]++
			continue
		}
		imported.Written++
	}
	return imported, nil
}

func archivedAddresses(ctx context.Context, archive *db.DB) ([]archiveRow, error) {
	type address struct {
		DID       string `db:"did"`
		LocalPart string
		CreatedAt string
	}
	old, err := archiveRows[address](ctx, archive, "select * from newsletter_addresses order by created_at, did")
	if err != nil {
		return nil, err
	}
	rows := make([]archiveRow, 0, len(old))
	for _, a := range old {
		var times archiveTimes
		created := times.at("created_at", a.CreatedAt)
		if times.err != nil {
			return nil, fmt.Errorf("%s: %w", a.LocalPart, times.err)
		}
		rows = append(rows, archiveRow{owner: a.DID, key: a.LocalPart, values: db.Values{"local_part": a.LocalPart, "created_at": created, "updated_at": created}})
	}
	return rows, nil
}

func archivedSources(ctx context.Context, archive *db.DB) ([]archiveRow, error) {
	type source struct {
		ID              string `db:"id"`
		DID             string `db:"did"`
		SourceKey       string
		IdentityKind    string
		IdentityValue   *string
		Title           string
		SenderName      *string
		SenderAddress   string
		Status          string
		AcceptAfter     *string
		IsPrimary       int64
		Tags            string
		FirstReceivedAt *string
		LastReceivedAt  *string
		CreatedAt       string
		UpdatedAt       string
		UnsubscribeURL  *string `db:"unsubscribe_url"`
		DeletedAt       *string
	}
	old, err := archiveRows[source](ctx, archive, "select * from newsletter_sources order by created_at, id")
	if err != nil {
		return nil, err
	}
	rows := make([]archiveRow, 0, len(old))
	for _, s := range old {
		var times archiveTimes
		values := db.Values{
			"id": s.ID, "source_key": s.SourceKey, "identity_kind": s.IdentityKind, "identity_value": s.IdentityValue,
			"title": s.Title, "sender_name": s.SenderName, "sender_address": s.SenderAddress, "status": s.Status,
			"accept_after": times.maybeAt("accept_after", s.AcceptAfter), "is_primary": s.IsPrimary == 1,
			"tags": times.tags("tags", s.Tags), "unsubscribe_url": s.UnsubscribeURL,
			"first_received_at": times.maybeAt("first_received_at", s.FirstReceivedAt),
			"last_received_at":  times.maybeAt("last_received_at", s.LastReceivedAt),
			"created_at":        times.at("created_at", s.CreatedAt),
			"updated_at":        times.at("updated_at", s.UpdatedAt),
			"deleted_at":        times.maybeAt("deleted_at", s.DeletedAt),
		}
		if times.err != nil {
			return nil, fmt.Errorf("%s: %w", s.ID, times.err)
		}
		rows = append(rows, archiveRow{owner: s.DID, key: s.ID, values: values})
	}
	return rows, nil
}

func archivedMessages(ctx context.Context, archive *db.DB) ([]archiveRow, error) {
	type message struct {
		ID                     string `db:"id"`
		DID                    string `db:"did"`
		SourceID               string
		EntrySlug              string
		DedupeKey              string
		MessageID              *string `db:"message_id"`
		Title                  *string
		SenderName             *string
		SenderAddress          string
		SentAt                 *string
		ReceivedAt             string
		BodyHTMLBlocked        *string `db:"body_html_blocked"`
		BodyHTMLRemote         *string `db:"body_html_remote"`
		BodyText               *string
		HasBlockedRemoteImages int64
		RemoteImagesAllowed    int64
		AttachmentSummary      *string
		StorageBytes           int64
		CreatedAt              string
		UpdatedAt              string
	}
	old, err := archiveRows[message](ctx, archive, "select * from newsletter_messages order by received_at, id")
	if err != nil {
		return nil, err
	}
	rows := make([]archiveRow, 0, len(old))
	for _, m := range old {
		var times archiveTimes
		values := db.Values{
			"id": m.ID, "source_id": m.SourceID, "slug": m.EntrySlug, "dedupe_key": m.DedupeKey, "message_id": m.MessageID,
			"title": m.Title, "sender_name": m.SenderName, "sender_address": m.SenderAddress,
			"sent_at":           times.maybeAt("sent_at", m.SentAt),
			"received_at":       times.at("received_at", m.ReceivedAt),
			"body_html_blocked": m.BodyHTMLBlocked, "body_html_remote": m.BodyHTMLRemote, "body_text": m.BodyText,
			"has_blocked_remote_images": m.HasBlockedRemoteImages == 1, "remote_images_allowed": m.RemoteImagesAllowed == 1,
			"attachment_summary": times.document("attachment_summary", m.AttachmentSummary),
			"storage_bytes":      m.StorageBytes,
			"created_at":         times.at("created_at", m.CreatedAt),
			"updated_at":         times.at("updated_at", m.UpdatedAt),
		}
		if times.err != nil {
			return nil, fmt.Errorf("%s: %w", m.ID, times.err)
		}
		rows = append(rows, archiveRow{owner: m.DID, key: m.ID, values: values})
	}
	return rows, nil
}

func archivedAssets(ctx context.Context, archive *db.DB) ([]archiveRow, error) {
	type asset struct {
		Token       string
		DID         string `db:"did"`
		MessageID   string `db:"message_id"`
		ContentID   string `db:"content_id"`
		MediaType   string
		Data        []byte
		ContentHash string
		CreatedAt   string
	}
	old, err := archiveRows[asset](ctx, archive, "select * from newsletter_inline_assets order by created_at, token")
	if err != nil {
		return nil, err
	}
	rows := make([]archiveRow, 0, len(old))
	for _, a := range old {
		var times archiveTimes
		values := db.Values{
			"token": a.Token, "message_id": a.MessageID, "content_id": a.ContentID, "media_type": a.MediaType,
			"data": a.Data, "content_hash": a.ContentHash, "created_at": times.at("created_at", a.CreatedAt),
		}
		if times.err != nil {
			return nil, fmt.Errorf("%s: %w", a.Token, times.err)
		}
		rows = append(rows, archiveRow{owner: a.DID, key: a.Token, values: values})
	}
	return rows, nil
}

func archivedSaves(ctx context.Context, archive *db.DB) ([]archiveRow, error) {
	type save struct {
		ID        string `db:"id"`
		DID       string `db:"did"`
		MessageID string `db:"message_id"`
		CreatedAt string
		Tags      string
	}
	old, err := archiveRows[save](ctx, archive, "select * from newsletter_saves order by created_at, id")
	if err != nil {
		return nil, err
	}
	rows := make([]archiveRow, 0, len(old))
	for _, s := range old {
		var times archiveTimes
		values := db.Values{"id": s.ID, "message_id": s.MessageID, "tags": times.tags("tags", s.Tags), "created_at": times.at("created_at", s.CreatedAt)}
		if times.err != nil {
			return nil, fmt.Errorf("%s: %w", s.ID, times.err)
		}
		rows = append(rows, archiveRow{owner: s.DID, key: s.ID, values: values})
	}
	return rows, nil
}

func archivedReceipts(ctx context.Context, archive *db.DB) ([]archiveRow, error) {
	type receipt struct {
		ID                 string `db:"id"`
		DID                string `db:"did"`
		EnvelopeFrom       string
		Recipient          string
		RecipientLocalPart string
		ReceivedAt         string
		RawMIME            []byte `db:"raw_mime"`
		ReservedBytes      int64
		Attempts           int64
		LastError          *string
		NextAttemptAt      *string
		CreatedAt          string
	}
	old, err := archiveRows[receipt](ctx, archive, "select * from newsletter_receipts order by created_at, id")
	if err != nil {
		return nil, err
	}
	rows := make([]archiveRow, 0, len(old))
	for _, r := range old {
		var times archiveTimes
		values := db.Values{
			"id": r.ID, "envelope_from": r.EnvelopeFrom, "recipient": r.Recipient, "recipient_local_part": r.RecipientLocalPart,
			"received_at": times.at("received_at", r.ReceivedAt), "raw_mime": r.RawMIME, "reserved_bytes": r.ReservedBytes,
			"attempts": r.Attempts, "last_error": r.LastError,
			"next_attempt_at": times.maybeAt("next_attempt_at", r.NextAttemptAt),
			"created_at":      times.at("created_at", r.CreatedAt),
		}
		if times.err != nil {
			return nil, fmt.Errorf("%s: %w", r.ID, times.err)
		}
		rows = append(rows, archiveRow{owner: r.DID, key: r.ID, values: values})
	}
	return rows, nil
}

const goneMessage = "its message is gone from the archive, so there is nothing to mark read"

func archivedOpens(ctx context.Context, archive *db.DB) ([]archiveRow, map[string]int, error) {
	type open struct {
		DID       string `db:"did"`
		EntrySlug string
		MessageID *string `db:"message_id"`
		OpenedAt  string
	}
	old, err := archiveRows[open](ctx, archive, `select o.did, o.entry_slug, m.id as message_id, o.opened_at
		from entry_opens o left join newsletter_messages m on m.did = o.did and m.entry_slug = o.entry_slug
		where o.kind = 'newsletter' order by o.did, o.entry_slug`)
	if err != nil {
		return nil, nil, err
	}
	var rows []archiveRow
	var skipped map[string]int
	for _, o := range old {
		if o.MessageID == nil {
			if skipped == nil {
				skipped = map[string]int{}
			}
			skipped[goneMessage]++
			continue
		}
		var times archiveTimes
		values := db.Values{"newsletter_message_id": *o.MessageID, "opened_at": times.at("opened_at", o.OpenedAt)}
		if times.err != nil {
			return nil, nil, fmt.Errorf("%s: %w", o.EntrySlug, times.err)
		}
		rows = append(rows, archiveRow{owner: o.DID, key: o.EntrySlug, values: values})
	}
	return rows, skipped, nil
}
