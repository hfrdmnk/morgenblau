package newsletters

import (
	"context"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
)

type messageRow struct {
	ID                     string             `db:"id"`
	Slug                   string             `db:"slug"`
	SourceID               string             `db:"source_id"`
	SourceTitle            string             `db:"source_title"`
	SourcePrimary          bool               `db:"source_primary"`
	Title                  *string            `db:"title"`
	SenderName             *string            `db:"sender_name"`
	SenderAddress          string             `db:"sender_address"`
	SentAt                 *time.Time         `db:"sent_at"`
	ReceivedAt             time.Time          `db:"received_at"`
	BodyHTMLBlocked        *string            `db:"body_html_blocked"`
	BodyHTMLRemote         *string            `db:"body_html_remote"`
	BodyText               *string            `db:"body_text"`
	HasBlockedRemoteImages bool               `db:"has_blocked_remote_images"`
	RemoteImagesAllowed    bool               `db:"remote_images_allowed"`
	SaveID                 *string            `db:"save_id"`
	SavedAt                *time.Time         `db:"saved_at"`
	SaveTags               *db.JSON[[]string] `db:"save_tags"`
}

type catchupRow struct {
	messageRow
	Opened             bool       `db:"opened"`
	PreviousReceivedAt *time.Time `db:"previous_received_at"`
	RecentCount        int64      `db:"recent_count"`
}

func SourceEntries(ctx context.Context, userID int64, sourceID string) ([]Entry, error) {
	if _, err := FindSource(ctx, userID, sourceID); err != nil {
		return nil, err
	}
	return entries(ctx, messages(userID).WhereEq("m.source_id", sourceID))
}

func MessageBySlug(ctx context.Context, userID int64, slug string) (Entry, error) {
	return entry(ctx, messages(userID).WhereEq("m.slug", slug))
}

func DigestEntries(ctx context.Context, userID int64, start, end time.Time) ([]Entry, error) {
	if start.IsZero() || end.IsZero() || !start.Before(end) {
		return nil, ErrInvalid
	}
	return entries(ctx, messages(userID).WhereEq("s.status", SourceActive).
		WhereGe("m.received_at", start).WhereLt("m.received_at", end))
}

func CatchupEntries(ctx context.Context, userID int64, start, end, frequencyStart time.Time) ([]CatchupEntry, error) {
	if !start.Before(end) || !frequencyStart.Before(end) {
		return nil, ErrInvalid
	}
	opened := sameOwner("entry_opens as o", "m").WhereColumn("o.newsletter_message_id", "=", "m.id").
		WhereLt("o.opened_at", end).SelectRaw("count(*) > 0")
	previous := sameOwner("newsletter_messages as p", "m").WhereColumn("p.source_id", "=", "m.source_id").
		WhereColumn("p.received_at", "<", "m.received_at").SelectRaw("max(p.received_at)")
	recent := sameOwner("newsletter_messages as c", "m").WhereColumn("c.source_id", "=", "m.source_id").
		WhereGe("c.received_at", frequencyStart).WhereLt("c.received_at", end).SelectRaw("count(*)")
	rows, err := messages(userID).WhereEq("s.status", SourceActive).
		WhereGe("m.received_at", start).WhereLt("m.received_at", end).
		SelectSub(opened, "opened").SelectSub(previous, "previous_received_at").SelectSub(recent, "recent_count").
		OrderByDesc("m.received_at").OrderByDesc("m.id").Get[catchupRow](ctx)
	if err != nil {
		return nil, err
	}
	out := make([]CatchupEntry, 0, len(rows))
	for _, row := range rows {
		out = append(out, CatchupEntry{
			Entry: row.entry(), SourceID: row.SourceID, Primary: row.SourcePrimary,
			PreviousReceivedAt: row.PreviousReceivedAt, RecentCount: row.RecentCount, Opened: row.Opened,
		})
	}
	return out, nil
}

func AllowRemoteImages(ctx context.Context, userID int64, messageID string) (Entry, error) {
	updated, err := owned("newsletter_messages", userID).WhereEq("id", messageID).
		Update(ctx, db.Values{"remote_images_allowed": true, "updated_at": date.Now(ctx)})
	if err != nil {
		return Entry{}, err
	}
	if updated == 0 {
		return Entry{}, ErrNotFound
	}
	return entry(ctx, messages(userID).WhereEq("m.id", messageID))
}

func MoveMessage(ctx context.Context, userID int64, messageID string, target MoveTarget) (Source, error) {
	target.SourceID = strings.TrimSpace(target.SourceID)
	target.NewSourceTitle = strings.TrimSpace(target.NewSourceTitle)
	if (target.SourceID == "") == (target.NewSourceTitle == "") {
		return Source{}, ErrInvalid
	}
	exists, err := owned("newsletter_messages", userID).WhereEq("id", messageID).Exists(ctx)
	if err != nil {
		return Source{}, err
	}
	if !exists {
		return Source{}, ErrNotFound
	}
	if target.SourceID != "" {
		destination, err := FindSource(ctx, userID, target.SourceID)
		if err != nil {
			return Source{}, err
		}
		if destination.Status != SourceActive {
			return Source{}, ErrInvalid
		}
	}
	destinationID := target.SourceID
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if destinationID == "" {
			created, err := createManualSource(ctx, userID, target.NewSourceTitle)
			if err != nil {
				return err
			}
			destinationID = created
		}
		if _, err := owned("newsletter_messages", userID).WhereEq("id", messageID).
			Update(ctx, db.Values{"source_id": destinationID, "updated_at": date.Now(ctx)}); err != nil {
			return err
		}
		return deleteEmptyDeletedSources(ctx, userID)
	})
	if err != nil {
		return Source{}, err
	}
	return FindSource(ctx, userID, destinationID)
}

func MarkOpened(ctx context.Context, userID int64, messageID string) error {
	exists, err := owned("newsletter_messages", userID).WhereEq("id", messageID).Exists(ctx)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	_, err = insertOwned(ctx, "entry_opens", userID, db.Values{"newsletter_message_id": messageID, "opened_at": date.Now(ctx)})
	return err
}

func FindInlineAsset(ctx context.Context, userID int64, token string) (InlineAsset, error) {
	type assetRow struct {
		MediaType   string `db:"media_type"`
		Data        []byte `db:"data"`
		ContentHash string `db:"content_hash"`
	}
	row, err := owned("newsletter_inline_assets", userID).WhereEq("token", token).
		Select("media_type", "data", "content_hash").First[assetRow](ctx)
	if db.IsNotFound(err) {
		return InlineAsset{}, ErrNotFound
	}
	if err != nil {
		return InlineAsset{}, err
	}
	return InlineAsset{MediaType: row.MediaType, Data: row.Data, ETag: row.ContentHash}, nil
}

func messages(userID int64) *db.Query {
	q := joinSameOwner(owned("newsletter_messages as m", userID), "newsletter_sources as s", "m", func(j *db.Query) *db.Query {
		return j.WhereColumn("s.id", "=", "m.source_id")
	})
	q = leftJoinSameOwner(q, "newsletter_saves as sv", "m", func(j *db.Query) *db.Query {
		return j.WhereColumn("sv.message_id", "=", "m.id")
	})
	return q.Select("m.id", "m.slug", "m.source_id", "s.title as source_title", "s.is_primary as source_primary",
		"m.title", "m.sender_name", "m.sender_address", "m.sent_at", "m.received_at",
		"m.body_html_blocked", "m.body_html_remote", "m.body_text", "m.has_blocked_remote_images", "m.remote_images_allowed",
		"sv.id as save_id", "sv.created_at as saved_at", "sv.tags as save_tags")
}

func entries(ctx context.Context, q *db.Query) ([]Entry, error) {
	rows, err := q.OrderByDesc("m.received_at").OrderByDesc("m.id").Get[messageRow](ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.entry())
	}
	return out, nil
}

func entry(ctx context.Context, q *db.Query) (Entry, error) {
	row, err := q.First[messageRow](ctx)
	if db.IsNotFound(err) {
		return Entry{}, ErrNotFound
	}
	if err != nil {
		return Entry{}, err
	}
	return row.entry(), nil
}

func (row messageRow) entry() Entry {
	body := row.BodyHTMLBlocked
	if row.RemoteImagesAllowed {
		body = row.BodyHTMLRemote
	}
	if body == nil {
		body = new(string)
	}
	title := ""
	if row.Title != nil {
		title = *row.Title
	}
	sourceTitle := row.SourceTitle
	var saved *SavedState
	if row.SaveID != nil {
		saved = &SavedState{Kind: "newsletter", ID: *row.SaveID, SavedAt: row.SavedAt}
		if row.SaveTags != nil {
			saved.Tags = row.SaveTags.V
		}
	}
	text := ""
	if row.BodyText != nil {
		text = *row.BodyText
	}
	return Entry{
		ID: row.ID, EntrySlug: row.Slug, Title: &title, ContentType: "newsletter", PublishedAt: row.ReceivedAt,
		Source: EntrySource{Kind: "newsletter", ID: row.SourceID, Title: &sourceTitle, Primary: row.SourcePrimary},
		Body:   body,
		Newsletter: MessageMeta{
			MessageID: row.ID, SenderName: row.SenderName, SenderAddress: row.SenderAddress, SentAt: row.SentAt,
			HasBlockedRemoteImages: row.HasBlockedRemoteImages && !row.RemoteImagesAllowed,
			RemoteImagesAllowed:    row.RemoteImagesAllowed,
		},
		SavedState: saved,
		Text:       text,
	}
}
