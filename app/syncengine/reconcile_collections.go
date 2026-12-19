package syncengine

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/atprepo"
	"app/atsession"
	"app/feedfinder"
	"app/lexicon"
	"app/models"
)

func (e Engine) reconcileCollections(ctx context.Context, user models.User, sess *atsession.Session) (*committed[models.Collection], error) {
	snapshotAt := date.Now(ctx)
	baseline, err := shownCollections(ctx, user.ID)
	if err != nil {
		return nil, err
	}

	records, err := e.repo().ListRecords(ctx, sess, lexicon.Collection)
	if err != nil {
		return nil, err
	}
	desired := make([]desiredRow, 0, len(records))
	for _, r := range records {
		if err := lexicon.ValidateRecordLenient(lexicon.Collection, r.Value); err != nil {
			slog.WarnContext(ctx, "sync: skipping collection that failed lexicon validation", "uri", r.URI, "err", err)
			continue
		}
		rkey := atprepo.RkeyFromATURI(r.URI)
		desired = append(desired, desiredRow{
			rkey: rkey,
			write: func(ctx context.Context) error {
				now := date.Now(ctx)
				_, err := db.Table("collections").UpsertSet(ctx,
					[]db.Values{{
						"user_id":     user.ID,
						"rkey":        rkey,
						"at_uri":      r.URI,
						"cid":         r.CID,
						"name":        optionalString(r.Value["name"]),
						"description": optionalString(r.Value["description"]),
						"items":       db.NewJSON(collectionItems(r.Value["items"])),
						"created_at":  now,
						"updated_at":  now,
					}},
					[]string{"user_id", "rkey"},
					db.Values{
						"at_uri":      db.Excluded("at_uri"),
						"cid":         db.Excluded("cid"),
						"name":        db.Excluded("name"),
						"description": db.Excluded("description"),
						"items":       db.Excluded("items"),
						"updated_at":  db.Excluded("updated_at"),
					},
				)
				return err
			},
		})
	}

	return reconcileCollection(ctx, e.transaction(), reconcilePass[models.Collection]{
		collection:           "collections",
		snapshotAt:           snapshotAt,
		baseline:             baseline,
		updatedAtOf:          func(row models.Collection) time.Time { return row.UpdatedAt },
		changedSinceSnapshot: collectionChangedSinceSnapshot,
		snapshot: func(ctx context.Context) ([]models.Collection, error) {
			return shownCollections(ctx, user.ID)
		},
		rkeyOf:  func(row models.Collection) string { return row.Rkey },
		desired: desired,
		deleteRow: func(ctx context.Context, rkey string) error {
			_, err := model.Query[models.Collection]().WhereEq("user_id", user.ID).WhereEq("rkey", rkey).Delete(ctx)
			return err
		},
	})
}

func shownCollections(ctx context.Context, userID int64) ([]models.Collection, error) {
	return model.Query[models.Collection]().WhereEq("user_id", userID).WhereNull("hidden_at").Get(ctx)
}

func collectionChangedSinceSnapshot(current, baseline models.Collection) bool {
	return current.AtURI != baseline.AtURI || current.CID != baseline.CID || !current.UpdatedAt.Equal(baseline.UpdatedAt)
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
