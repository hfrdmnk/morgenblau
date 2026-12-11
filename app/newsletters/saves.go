package newsletters

import (
	"context"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/str"
)

func SaveMessage(ctx context.Context, userID int64, messageID string) (string, error) {
	exists, err := owned("newsletter_messages", userID).WhereEq("id", messageID).Exists(ctx)
	if err != nil {
		return "", err
	}
	if !exists {
		return "", ErrNotFound
	}
	if _, err := insertOwned(ctx, "newsletter_saves", userID, db.Values{
		"id": str.ULID(), "message_id": messageID, "created_at": date.Now(ctx),
	}); err != nil {
		return "", err
	}
	return owned("newsletter_saves", userID).WhereEq("message_id", messageID).Value[string](ctx, "id")
}

func DeleteSave(ctx context.Context, userID int64, saveID string) error {
	messageID, err := owned("newsletter_saves", userID).WhereEq("id", saveID).Value[string](ctx, "message_id")
	if db.IsNotFound(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := owned("newsletter_saves", userID).WhereEq("id", saveID).Delete(ctx); err != nil {
			return err
		}
		stoppedSource := sameOwner("newsletter_sources as src", "m").WhereColumn("src.id", "=", "m.source_id").WhereEq("src.status", SourceStopped)
		if _, err := owned("newsletter_messages as m", userID).WhereEq("m.id", messageID).WhereExists(stoppedSource).
			WhereNotExists(sameOwner("newsletter_saves as sv", "m").WhereColumn("sv.message_id", "=", "m.id")).
			Delete(ctx); err != nil {
			return err
		}
		return deleteEmptyDeletedSources(ctx, userID)
	})
}

func SetSaveTags(ctx context.Context, userID int64, saveID string, tags []string) ([]string, error) {
	cleaned, err := cleanTags(tags)
	if err != nil {
		return nil, err
	}
	if len(cleaned) > MaxSaveTags {
		return nil, ErrInvalid
	}
	updated, err := owned("newsletter_saves", userID).WhereEq("id", saveID).Update(ctx, db.Values{"tags": db.NewJSON(cleaned)})
	if err != nil {
		return nil, err
	}
	if updated == 0 {
		return nil, ErrNotFound
	}
	return cleaned, nil
}

func SaveTags(ctx context.Context, userID int64) ([]string, error) {
	lists, err := owned("newsletter_saves", userID).WhereJSONLength("tags", ">", 0).Pluck[db.JSON[[]string]](ctx, "tags")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, list := range lists {
		out = append(out, list.V...)
	}
	return out, nil
}

func Saves(ctx context.Context, userID int64) ([]SaveItem, error) {
	return saves(ctx, saveQuery(userID), true)
}

func SaveList(ctx context.Context, userID int64) ([]SaveItem, error) {
	return saves(ctx, saveQuery(userID), false)
}

func SaveTexts(ctx context.Context, userID int64, ids []string) (map[string]string, error) {
	if len(ids) == 0 {
		return map[string]string{}, nil
	}
	items, err := saves(ctx, saveQuery(userID).WhereIn("sv.id", ids), true)
	if err != nil {
		return nil, err
	}
	texts := make(map[string]string, len(items))
	for _, item := range items {
		texts[item.ID] = item.Text
	}
	return texts, nil
}

func SaveCount(ctx context.Context, userID int64) (int, error) {
	return owned("newsletter_saves", userID).Count(ctx)
}

func saveQuery(userID int64) *db.Query {
	q := joinSameOwner(owned("newsletter_saves as sv", userID), "newsletter_messages as m", "sv", func(j *db.Query) *db.Query {
		return j.WhereColumn("m.id", "=", "sv.message_id")
	})
	return joinSameOwner(q, "newsletter_sources as src", "m", func(j *db.Query) *db.Query {
		return j.WhereColumn("src.id", "=", "m.source_id")
	})
}

func saves(ctx context.Context, query *db.Query, withText bool) ([]SaveItem, error) {
	type saveRow struct {
		ID          string            `db:"id"`
		MessageID   string            `db:"message_id"`
		CreatedAt   time.Time         `db:"created_at"`
		Tags        db.JSON[[]string] `db:"tags"`
		Slug        string            `db:"slug"`
		Title       *string           `db:"title"`
		BodyText    *string           `db:"body_text"`
		SourceID    string            `db:"source_id"`
		SourceTitle string            `db:"source_title"`
	}
	columns := []string{"sv.id", "sv.message_id", "sv.created_at", "sv.tags", "m.slug", "m.title", "src.id as source_id", "src.title as source_title"}
	if withText {
		columns = append(columns, "m.body_text")
	}
	rows, err := query.Select(columns...).OrderByDesc("sv.created_at").OrderByDesc("sv.id").Get[saveRow](ctx)
	if err != nil {
		return nil, err
	}
	items := make([]SaveItem, 0, len(rows))
	for _, row := range rows {
		sourceTitle := row.SourceTitle
		item := SaveItem{
			Kind: "newsletter", ID: row.ID, MessageID: row.MessageID, CreatedAt: row.CreatedAt, EntrySlug: row.Slug,
			Tags: row.Tags.V, Source: EntrySource{Kind: "newsletter", ID: row.SourceID, Title: &sourceTitle},
		}
		if row.Title != nil {
			item.Title = *row.Title
		}
		if row.BodyText != nil {
			item.Text = *row.BodyText
		}
		items = append(items, item)
	}
	return items, nil
}

func ActiveSourcesByOwner(ctx context.Context) (map[int64]int64, error) {
	type ownerCount struct {
		UserID int64 `db:"user_id"`
		Active int64 `db:"active"`
	}
	rows, err := db.Table("newsletter_sources").WhereEq("status", SourceActive).WhereNull("deleted_at").
		Select("user_id").SelectRaw("count(*) as active").GroupBy("user_id").Get[ownerCount](ctx)
	if err != nil {
		return nil, err
	}
	counts := make(map[int64]int64, len(rows))
	for _, row := range rows {
		counts[row.UserID] = row.Active
	}
	return counts, nil
}
