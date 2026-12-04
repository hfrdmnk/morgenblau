package syncengine

import (
	"context"
	"slices"
	"time"

	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/atsession"
	"app/models"
)

func (e Engine) reconcileSaves(ctx context.Context, user models.User, sess *atsession.Session) (*committed[models.Save], error) {
	snapshotAt := date.Now(ctx)
	baseline, err := readerSaves(ctx, user.ID)
	if err != nil {
		return nil, err
	}

	remote, err := listSaves(ctx, e.repo(), sess)
	if err != nil {
		return nil, err
	}

	desired := make([]desiredRow, 0, len(remote))
	for _, r := range remote {
		desired = append(desired, desiredRow{
			rkey: r.Rkey,
			write: func(ctx context.Context) error {
				now := date.Now(ctx)
				_, err := db.Table("saves").UpsertSet(ctx,
					[]db.Values{{
						"user_id":    user.ID,
						"rkey":       r.Rkey,
						"at_uri":     r.URI,
						"item_url":   r.ItemURL,
						"feed_url":   nilIfEmpty(r.FeedURL),
						"tags":       db.NewJSON(nonNilTags(r.Tags)),
						"created_at": createdAtOrNow(r.CreatedAt, now),
						"updated_at": now,
					}},
					[]string{"user_id", "rkey"},
					db.Values{
						"at_uri":     db.Excluded("at_uri"),
						"item_url":   db.Excluded("item_url"),
						"feed_url":   db.Excluded("feed_url"),
						"tags":       db.Excluded("tags"),
						"updated_at": db.Excluded("updated_at"),
					},
				)
				return err
			},
		})
	}

	return reconcileCollection(ctx, e.transaction(), reconcilePass[models.Save]{
		collection:           "saves",
		snapshotAt:           snapshotAt,
		baseline:             baseline,
		updatedAtOf:          func(row models.Save) time.Time { return row.UpdatedAt },
		changedSinceSnapshot: saveChangedSinceSnapshot,
		snapshot: func(ctx context.Context) ([]models.Save, error) {
			return readerSaves(ctx, user.ID)
		},
		rkeyOf:  func(row models.Save) string { return row.Rkey },
		desired: desired,
		deleteRow: func(ctx context.Context, rkey string) error {
			_, err := model.Query[models.Save]().WhereEq("user_id", user.ID).WhereEq("rkey", rkey).Delete(ctx)
			return err
		},
	})
}

func readerSaves(ctx context.Context, userID int64) ([]models.Save, error) {
	return model.Query[models.Save]().WhereEq("user_id", userID).Get(ctx)
}

func saveChangedSinceSnapshot(current, baseline models.Save) bool {
	return current.AtURI != baseline.AtURI || current.ItemURL != baseline.ItemURL || !current.CreatedAt.Equal(baseline.CreatedAt) ||
		!current.UpdatedAt.Equal(baseline.UpdatedAt) || optionalStringChanged(current.FeedURL, baseline.FeedURL) ||
		!slices.Equal(current.Tags.V, baseline.Tags.V)
}

func createdAtOrNow(createdAt string, now time.Time) time.Time {
	if d, err := syntax.ParseDatetimeLenient(createdAt); err == nil && !d.Time().IsZero() {
		return d.Time()
	}
	return now
}
