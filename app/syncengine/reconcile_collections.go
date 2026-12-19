package syncengine

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/atprepo"
	"app/atsession"
	"app/feedfinder"
	"app/lexicon"
	"app/models"
)

func (e Engine) reconcileCollections(ctx context.Context, user models.User, sess *atsession.Session) error {
	records, err := e.repo().ListRecords(ctx, sess, lexicon.Collection)
	if err != nil {
		return err
	}
	now := date.Now(ctx)
	rows := make([]db.Values, 0, len(records))
	rkeys := make([]string, 0, len(records))
	for _, r := range records {
		if err := lexicon.ValidateRecordLenient(lexicon.Collection, r.Value); err != nil {
			slog.WarnContext(ctx, "sync: skipping collection that failed lexicon validation", "uri", r.URI, "err", err)
			continue
		}
		rkey := atprepo.RkeyFromATURI(r.URI)
		rkeys = append(rkeys, rkey)
		rows = append(rows, db.Values{
			"user_id":     user.ID,
			"rkey":        rkey,
			"at_uri":      r.URI,
			"cid":         r.CID,
			"name":        optionalString(r.Value["name"]),
			"description": optionalString(r.Value["description"]),
			"items":       db.NewJSON(collectionItems(r.Value["items"])),
			"created_at":  now,
			"updated_at":  now,
		})
	}
	return e.transaction()(ctx, func(ctx context.Context) error {
		gone := model.Query[models.Collection]().WhereEq("user_id", user.ID).WhereNull("hidden_at")
		if len(rkeys) > 0 {
			gone = gone.WhereNotIn("rkey", rkeys)
		}
		if _, err := gone.Delete(ctx); err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		_, err := db.Table("collections").UpsertSet(ctx, rows, []string{"user_id", "rkey"}, db.Values{
			"at_uri":      db.Excluded("at_uri"),
			"cid":         db.Excluded("cid"),
			"name":        db.Excluded("name"),
			"description": db.Excluded("description"),
			"items":       db.Excluded("items"),
			"updated_at":  db.Excluded("updated_at"),
		})
		return err
	})
}

func collectionItems(v any) []models.CollectionItem {
	raw, _ := v.([]any)
	items := make([]models.CollectionItem, 0, len(raw))
	for _, entry := range raw {
		value, _ := entry.(map[string]any)
		source, _ := value["source"].(map[string]any)
		title, _ := value["title"].(string)
		item := models.CollectionItem{Title: title}
		switch source["$type"] {
		case lexicon.SourceRSS:
			item.Kind = kindRSS
			item.Key, _ = source["feedUrl"].(string)
			item.SiteURL, _ = source["siteUrl"].(string)
		case lexicon.SourceStandard:
			item.Kind = kindStandardfeed
			item.Key, _ = source["publication"].(string)
		}
		if item.Key != "" {
			items = append(items, item)
		}
	}
	return items
}

func (e Engine) dropUnfollowedRecommendations(ctx context.Context, user models.User, sess *atsession.Session) error {
	mirrored, err := model.Query[models.Collection]().WhereEq("user_id", user.ID).WhereEq("rkey", lexicon.OwnCollection).First(ctx)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	followed, err := db.Table("subscriptions as s").
		Join("feeds as f", "f.id", "=", "s.feed_id").
		WhereEq("s.user_id", user.ID).
		Pluck[string](ctx, "f.feed_url")
	if err != nil {
		return err
	}
	unfollowed := func(item models.CollectionItem) bool {
		return !slices.ContainsFunc(followed, func(feedURL string) bool { return feedfinder.SameFeedURL(feedURL, item.Key) })
	}
	if !slices.ContainsFunc(mirrored.Items.V, unfollowed) {
		return nil
	}

	record, err := e.repo().GetRecord(ctx, sess, lexicon.Collection, lexicon.OwnCollection)
	if err != nil {
		return fmt.Errorf("read recommendations: %w", err)
	}
	listed, _ := record.Value["items"].([]any)
	kept := slices.DeleteFunc(slices.Clone(listed), func(entry any) bool {
		items := collectionItems([]any{entry})
		return len(items) == 1 && unfollowed(items[0])
	})
	if len(kept) == len(listed) {
		return nil
	}
	value := maps.Clone(record.Value)
	value["items"] = kept
	if err := lexicon.ValidateRecord(lexicon.Collection, value); err != nil {
		return fmt.Errorf("recommendations without unfollowed sources: %w", err)
	}
	ref, err := e.repo().PutRecordIfCID(ctx, sess, lexicon.Collection, lexicon.OwnCollection, value, record.CID)
	if err != nil {
		return fmt.Errorf("drop unfollowed recommendations: %w", err)
	}
	_, err = db.Table("collections").WhereEq("id", mirrored.ID).Update(ctx, db.Values{
		"cid":        ref.CID,
		"items":      db.NewJSON(collectionItems(kept)),
		"updated_at": date.Now(ctx),
	})
	return err
}

func optionalString(v any) *string {
	if s, ok := v.(string); ok && s != "" {
		return &s
	}
	return nil
}
