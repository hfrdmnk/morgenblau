package newsletter

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/oklog/ulid/v2"

	"morgenblau/internal/database"
	"morgenblau/internal/database/db"
)

type Service struct {
	reader             *sql.DB
	writer             *sql.DB
	read               *db.Queries
	domain             string
	ownerStorageBytes  int64
	globalStorageBytes int64
	wake               chan struct{}
	now                func() time.Time
	newLocalPart       func() (string, error)
}

func NewService(reader, writer *sql.DB, cfg Config) *Service {
	if cfg.OwnerStorageBytes <= 0 {
		cfg.OwnerStorageBytes = defaultOwnerStorageBytes
	}
	if cfg.GlobalStorageBytes <= 0 {
		cfg.GlobalStorageBytes = defaultGlobalStorageBytes
	}
	return &Service{
		reader:             reader,
		writer:             writer,
		read:               db.New(reader),
		domain:             strings.ToLower(strings.TrimSpace(cfg.Domain)),
		ownerStorageBytes:  cfg.OwnerStorageBytes,
		globalStorageBytes: cfg.GlobalStorageBytes,
		wake:               make(chan struct{}, 1),
		now:                time.Now,
		newLocalPart:       randomLocalPart,
	}
}

func (s *Service) Address(ctx context.Context, did string) (string, error) {
	did = strings.TrimSpace(did)
	if did == "" {
		return "", ErrInvalid
	}
	if s.domain == "" {
		return "", ErrUnavailable
	}
	row, err := s.read.GetNewsletterAddress(ctx, did)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return row.LocalPart + "@" + s.domain, nil
}

func (s *Service) CreateAddress(ctx context.Context, did string) (string, error) {
	did = strings.TrimSpace(did)
	if did == "" {
		return "", ErrInvalid
	}
	if s.domain == "" {
		return "", ErrUnavailable
	}
	if address, err := s.Address(ctx, did); err == nil {
		return address, nil
	} else if !errors.Is(err, ErrNotFound) {
		return "", err
	}
	for {
		localPart, err := s.newLocalPart()
		if err != nil {
			return "", fmt.Errorf("generate newsletter address: %w", err)
		}
		now := formatTime(s.now())
		if err := database.WithTx(ctx, s.writer, func(q *db.Queries) error {
			return q.CreateNewsletterAddress(ctx, db.CreateNewsletterAddressParams{Did: did, LocalPart: localPart, CreatedAt: now})
		}); err != nil {
			return "", err
		}
		address, err := s.Address(ctx, did)
		if !errors.Is(err, ErrNotFound) {
			return address, err
		}
	}
}

func (s *Service) ListSources(ctx context.Context, did string) (SourceGroups, error) {
	now := s.now().UTC()
	rows, err := s.read.ListNewsletterSources(ctx, db.ListNewsletterSourcesParams{
		Did:          did,
		ReceivedAt:   formatTime(now.AddDate(0, 0, -7)),
		ReceivedAt_2: formatTime(now),
		ReceivedAt_3: formatTime(now.AddDate(0, 0, -28)),
		ReceivedAt_4: formatTime(now.AddDate(0, 0, -56)),
		ReceivedAt_5: formatTime(now.AddDate(0, 0, -84)),
	})
	if err != nil {
		return SourceGroups{}, err
	}
	result := SourceGroups{Active: []Source{}, Stopped: []Source{}}
	for _, row := range rows {
		source, err := sourceFromListRow(row)
		if err != nil {
			return SourceGroups{}, err
		}
		if source.Status == SourceStopped {
			result.Stopped = append(result.Stopped, source)
		} else {
			result.Active = append(result.Active, source)
		}
	}
	return result, nil
}

func (s *Service) GetSource(ctx context.Context, did, id string) (Source, error) {
	now := s.now().UTC()
	row, err := s.read.GetNewsletterSourceWithStats(ctx, db.GetNewsletterSourceWithStatsParams{
		Did:          did,
		ID:           id,
		ReceivedAt:   formatTime(now.AddDate(0, 0, -7)),
		ReceivedAt_2: formatTime(now),
		ReceivedAt_3: formatTime(now.AddDate(0, 0, -28)),
		ReceivedAt_4: formatTime(now.AddDate(0, 0, -56)),
		ReceivedAt_5: formatTime(now.AddDate(0, 0, -84)),
	})
	if err != nil {
		return Source{}, publicDBError(err)
	}
	source, err := sourceFromRow(db.NewsletterSource{
		ID: row.ID, Did: row.Did, SourceKey: row.SourceKey, IdentityKind: row.IdentityKind,
		IdentityValue: row.IdentityValue, Title: row.Title, SenderName: row.SenderName,
		SenderAddress: row.SenderAddress, Status: row.Status, IsPrimary: row.IsPrimary,
		Tags: row.Tags, FirstReceivedAt: row.FirstReceivedAt, LastReceivedAt: row.LastReceivedAt,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, UnsubscribeUrl: row.UnsubscribeUrl,
	})
	if err != nil {
		return Source{}, err
	}
	source.LatestEntrySlug = row.LatestEntrySlug
	source.IssueCount = row.IssueCount
	source.SavedCount = row.SavedCount
	source.Count7d = row.Count7d
	source.Count28d = row.Count28d
	source.Count56d = row.Count56d
	source.Count84d = row.Count84d
	return source, nil
}

func (s *Service) PatchSource(ctx context.Context, did, id string, patch SourcePatch) (Source, error) {
	params := db.PatchNewsletterSourceParams{Did: did, ID: id, UpdatedAt: formatTime(s.now())}
	if patch.Title != nil {
		title := strings.TrimSpace(*patch.Title)
		if title == "" {
			return Source{}, ErrInvalid
		}
		params.Title = &title
	}
	if patch.Primary != nil {
		primary := boolInt(*patch.Primary)
		params.IsPrimary = &primary
	}
	if patch.Tags != nil {
		tags, err := cleanTags(*patch.Tags)
		if err != nil {
			return Source{}, err
		}
		encoded, _ := json.Marshal(tags)
		tagsJSON := string(encoded)
		params.Tags = &tagsJSON
	}
	err := database.WithTx(ctx, s.writer, func(q *db.Queries) error {
		rows, err := q.PatchNewsletterSource(ctx, params)
		if err == nil && rows == 0 {
			return ErrNotFound
		}
		return err
	})
	if err != nil {
		return Source{}, err
	}
	return s.GetSource(ctx, did, id)
}

func (s *Service) StopSource(ctx context.Context, did, id string) (Source, error) {
	if _, err := s.GetSource(ctx, did, id); err != nil {
		return Source{}, err
	}
	err := database.WithTx(ctx, s.writer, func(q *db.Queries) error {
		if err := q.SetNewsletterSourceStatus(ctx, db.SetNewsletterSourceStatusParams{Did: did, ID: id, Status: string(SourceStopped), UpdatedAt: formatTime(s.now())}); err != nil {
			return err
		}
		return q.DeleteUnsavedNewsletterMessages(ctx, db.DeleteUnsavedNewsletterMessagesParams{Did: did, SourceID: id})
	})
	if err != nil {
		return Source{}, err
	}
	return s.GetSource(ctx, did, id)
}

func (s *Service) EnableSource(ctx context.Context, did, id string) (Source, error) {
	if _, err := s.GetSource(ctx, did, id); err != nil {
		return Source{}, err
	}
	if err := database.WithTx(ctx, s.writer, func(q *db.Queries) error {
		acceptAfter := formatTime(s.now())
		return q.EnableNewsletterSource(ctx, db.EnableNewsletterSourceParams{Did: did, ID: id, AcceptAfter: &acceptAfter})
	}); err != nil {
		return Source{}, err
	}
	return s.GetSource(ctx, did, id)
}

func (s *Service) UnsubscribeURL(ctx context.Context, did, id string) (string, error) {
	url, err := s.read.GetNewsletterSourceUnsubscribeURL(ctx, db.GetNewsletterSourceUnsubscribeURLParams{Did: did, ID: id})
	if err != nil {
		return "", publicDBError(err)
	}
	if url == nil {
		return "", ErrUnsubscribeUnsupported
	}
	return *url, nil
}

func (s *Service) DeleteSource(ctx context.Context, did, id string) error {
	return database.WithTx(ctx, s.writer, func(q *db.Queries) error {
		deletedAt := formatTime(s.now())
		rows, err := q.MarkNewsletterSourceDeleted(ctx, db.MarkNewsletterSourceDeletedParams{Did: did, ID: id, DeletedAt: &deletedAt})
		if err != nil {
			return err
		}
		if rows == 0 {
			return ErrNotFound
		}
		if err := q.DeleteUnsavedNewsletterMessages(ctx, db.DeleteUnsavedNewsletterMessagesParams{Did: did, SourceID: id}); err != nil {
			return err
		}
		return q.DeleteEmptyDeletedNewsletterSources(ctx, did)
	})
}

func (s *Service) ListSourceMessages(ctx context.Context, did, sourceID string) ([]Message, error) {
	if _, err := s.GetSource(ctx, did, sourceID); err != nil {
		return nil, err
	}
	rows, err := s.read.ListNewsletterMessagesForSource(ctx, db.ListNewsletterMessagesForSourceParams{Did: did, SourceID: sourceID})
	if err != nil {
		return nil, err
	}
	items := make([]Message, 0, len(rows))
	for _, row := range rows {
		message, err := messageFromSourceRow(row)
		if err != nil {
			return nil, err
		}
		items = append(items, message)
	}
	return items, nil
}

func (s *Service) GetMessageBySlug(ctx context.Context, did, slug string) (Message, error) {
	row, err := s.read.GetNewsletterMessageBySlug(ctx, db.GetNewsletterMessageBySlugParams{Did: did, EntrySlug: slug})
	if err != nil {
		return Message{}, publicDBError(err)
	}
	return messageFromSlugRow(row)
}

func (s *Service) AllowRemoteImages(ctx context.Context, did, messageID string) (Message, error) {
	if _, err := s.getMessage(ctx, did, messageID); err != nil {
		return Message{}, err
	}
	if err := database.WithTx(ctx, s.writer, func(q *db.Queries) error {
		return q.AllowNewsletterRemoteImages(ctx, db.AllowNewsletterRemoteImagesParams{Did: did, ID: messageID, UpdatedAt: formatTime(s.now())})
	}); err != nil {
		return Message{}, err
	}
	return s.getMessage(ctx, did, messageID)
}

func (s *Service) MoveMessage(ctx context.Context, did, messageID string, target MoveTarget) (Source, error) {
	target.SourceID = strings.TrimSpace(target.SourceID)
	target.NewSourceTitle = strings.TrimSpace(target.NewSourceTitle)
	if (target.SourceID == "") == (target.NewSourceTitle == "") {
		return Source{}, ErrInvalid
	}
	if _, err := s.getMessage(ctx, did, messageID); err != nil {
		return Source{}, err
	}
	destinationID := target.SourceID
	if destinationID != "" {
		destination, err := s.GetSource(ctx, did, destinationID)
		if err != nil {
			return Source{}, err
		}
		if destination.Status != SourceActive {
			return Source{}, ErrInvalid
		}
	} else {
		destinationID = ulid.Make().String()
		now := formatTime(s.now())
		if err := database.WithTx(ctx, s.writer, func(q *db.Queries) error {
			if err := q.CreateManualNewsletterSource(ctx, db.CreateManualNewsletterSourceParams{
				ID: destinationID, Did: did, SourceKey: "manual:" + destinationID,
				Title: target.NewSourceTitle, CreatedAt: now,
			}); err != nil {
				return err
			}
			if err := q.MoveNewsletterMessage(ctx, db.MoveNewsletterMessageParams{Did: did, ID: messageID, SourceID: destinationID, UpdatedAt: now}); err != nil {
				return err
			}
			return q.DeleteEmptyDeletedNewsletterSources(ctx, did)
		}); err != nil {
			return Source{}, err
		}
		return s.GetSource(ctx, did, destinationID)
	}
	if err := database.WithTx(ctx, s.writer, func(q *db.Queries) error {
		if err := q.MoveNewsletterMessage(ctx, db.MoveNewsletterMessageParams{Did: did, ID: messageID, SourceID: destinationID, UpdatedAt: formatTime(s.now())}); err != nil {
			return err
		}
		return q.DeleteEmptyDeletedNewsletterSources(ctx, did)
	}); err != nil {
		return Source{}, err
	}
	return s.GetSource(ctx, did, destinationID)
}

func (s *Service) SaveMessage(ctx context.Context, did, messageID string) (Save, error) {
	id := ulid.Make().String()
	now := formatTime(s.now())
	if err := database.WithTx(ctx, s.writer, func(q *db.Queries) error {
		if _, err := q.GetNewsletterMessage(ctx, db.GetNewsletterMessageParams{Did: did, ID: messageID}); err != nil {
			return publicDBError(err)
		}
		return q.CreateNewsletterSave(ctx, db.CreateNewsletterSaveParams{ID: id, Did: did, MessageID: messageID, CreatedAt: now})
	}); err != nil {
		return Save{}, err
	}
	row, err := s.read.GetNewsletterSaveForMessage(ctx, db.GetNewsletterSaveForMessageParams{Did: did, MessageID: messageID})
	if err != nil {
		return Save{}, err
	}
	created, err := parseTime(row.CreatedAt)
	if err != nil {
		return Save{}, err
	}
	return Save{ID: row.ID, MessageID: row.MessageID, CreatedAt: created}, nil
}

func (s *Service) DeleteSave(ctx context.Context, did, saveID string) error {
	row, err := s.read.GetNewsletterSave(ctx, db.GetNewsletterSaveParams{Did: did, ID: saveID})
	if err != nil {
		return publicDBError(err)
	}
	return database.WithTx(ctx, s.writer, func(q *db.Queries) error {
		if err := q.DeleteNewsletterSave(ctx, db.DeleteNewsletterSaveParams{Did: did, ID: saveID}); err != nil {
			return err
		}
		if err := q.DeleteStoppedUnsavedNewsletterMessage(ctx, db.DeleteStoppedUnsavedNewsletterMessageParams{Did: did, ID: row.MessageID}); err != nil {
			return err
		}
		return q.DeleteEmptyDeletedNewsletterSources(ctx, did)
	})
}

func (s *Service) SetSaveTags(ctx context.Context, did, saveID string, tags []string) ([]string, error) {
	cleaned, err := cleanTags(tags)
	if err != nil {
		return nil, err
	}
	if len(cleaned) > maxSaveTags {
		return nil, ErrInvalid
	}
	encoded, _ := json.Marshal(cleaned)
	err = database.WithTx(ctx, s.writer, func(q *db.Queries) error {
		rows, err := q.UpdateNewsletterSaveTags(ctx, db.UpdateNewsletterSaveTagsParams{Did: did, ID: saveID, Tags: string(encoded)})
		if err == nil && rows == 0 {
			return ErrNotFound
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return cleaned, nil
}

func (s *Service) ListSaveTags(ctx context.Context, did string) ([]string, error) {
	rows, err := s.read.ListNewsletterSaveTags(ctx, did)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, row := range rows {
		out = append(out, parseTags(row)...)
	}
	return out, nil
}

func (s *Service) ListSaves(ctx context.Context, did string) ([]SaveItem, error) {
	rows, err := s.read.ListNewsletterSaves(ctx, did)
	if err != nil {
		return nil, err
	}
	items := make([]SaveItem, 0, len(rows))
	for _, row := range rows {
		created, err := parseTime(row.CreatedAt)
		if err != nil {
			return nil, err
		}
		received, err := parseTime(row.ReceivedAt)
		if err != nil {
			return nil, err
		}
		items = append(items, SaveItem{ID: row.ID, MessageID: row.MessageID, CreatedAt: created, Title: deref(row.Title), EntrySlug: row.EntrySlug, ReceivedAt: received, SourceID: row.SourceID, SourceTitle: row.SourceTitle, Text: deref(row.BodyText), Tags: parseTags(row.Tags)})
	}
	return items, nil
}

func (s *Service) ListDigestMessages(ctx context.Context, did string, start, end time.Time) ([]Message, error) {
	if start.IsZero() || end.IsZero() || !start.Before(end) {
		return nil, ErrInvalid
	}
	rows, err := s.read.ListNewsletterMessagesForDigest(ctx, db.ListNewsletterMessagesForDigestParams{Did: did, ReceivedAt: formatTime(start), ReceivedAt_2: formatTime(end)})
	if err != nil {
		return nil, err
	}
	items := make([]Message, 0, len(rows))
	for _, row := range rows {
		message, err := messageFromDigestRow(row)
		if err != nil {
			return nil, err
		}
		items = append(items, message)
	}
	return items, nil
}

func (s *Service) ListCatchupMessages(ctx context.Context, did string, start, end, frequencyStart time.Time) ([]CatchupMessage, error) {
	if !start.Before(end) || !frequencyStart.Before(end) {
		return nil, ErrInvalid
	}
	rows, err := s.read.ListNewsletterCatchupCandidates(ctx, db.ListNewsletterCatchupCandidatesParams{
		Did: did, Since: formatTime(start), Until: formatTime(end), FrequencySince: formatTime(frequencyStart),
	})
	if err != nil {
		return nil, err
	}
	items := make([]CatchupMessage, 0, len(rows))
	for _, row := range rows {
		item, err := catchupMessageFromRow(row)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func (s *Service) MarkOpened(ctx context.Context, did, messageID string) error {
	opened := formatTime(s.now())
	var affected int64
	err := database.WithTx(ctx, s.writer, func(q *db.Queries) error {
		var err error
		affected, err = q.MarkNewsletterMessageOpened(ctx, db.MarkNewsletterMessageOpenedParams{Did: did, ID: messageID, OpenedAt: opened})
		return err
	})
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Service) GetInlineAsset(ctx context.Context, did, token string) (InlineAsset, error) {
	row, err := s.read.GetNewsletterInlineAsset(ctx, db.GetNewsletterInlineAssetParams{Did: did, Token: token})
	if err != nil {
		return InlineAsset{}, publicDBError(err)
	}
	return InlineAsset{MediaType: row.MediaType, Data: row.Data, ETag: row.ContentHash}, nil
}

const maxTagLength = 64

const maxSaveTags = 10

func cleanTags(tags []string) ([]string, error) {
	seen := make(map[string]struct{}, len(tags))
	cleaned := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" || utf8.RuneCountInString(tag) > maxTagLength {
			return nil, ErrInvalid
		}
		key := strings.ToLower(tag)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		cleaned = append(cleaned, tag)
	}
	return cleaned, nil
}

func publicDBError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

const databaseTimeLayout = "2006-01-02T15:04:05.000000000Z07:00"

func formatTime(value time.Time) string { return value.UTC().Format(databaseTimeLayout) }

func parseTime(value string) (time.Time, error) { return time.Parse(time.RFC3339Nano, value) }

func parseOptionalTime(value *string) (*time.Time, error) {
	if value == nil {
		return nil, nil
	}
	parsed, err := parseTime(*value)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

func boolInt(value bool) int64 {
	if value {
		return 1
	}
	return 0
}

func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (s *Service) CountActiveSourcesByOwner(ctx context.Context) (map[string]int64, error) {
	rows, err := s.read.CountActiveNewsletterSourcesByOwner(ctx)
	if err != nil {
		return nil, err
	}
	counts := make(map[string]int64, len(rows))
	for _, row := range rows {
		counts[row.Did] = row.Active
	}
	return counts, nil
}
