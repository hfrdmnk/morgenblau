package syncengine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/atsession"
	"app/lexicon"
	"app/models"
)

type subscriptionRow struct {
	userID      int64
	rkey        string
	atURI       string
	kind        string
	sidecarRkey *string
	title       *string
	primary     bool
	tags        []string
	viaURI      *string
	viaCID      *string
}

func (e Engine) reconcileSubscriptions(
	ctx context.Context,
	user models.User,
	sess *atsession.Session,
	snapshot []models.Subscription,
	snapshotAt time.Time,
	onAdded func(feedURL string),
) (rss, standardfeed *committed[models.Subscription], err error) {
	remote, err := listSubscriptions(ctx, e.repo(), sess)
	if err != nil {
		return nil, nil, err
	}
	standard, err := listStandardSubscriptions(ctx, e.repo(), sess)
	if err != nil {
		return nil, nil, err
	}
	rss, rssErr := e.reconcileRSS(ctx, user, snapshot, snapshotAt, remote, onAdded)
	standardfeed, standardErr := e.reconcileStandardfeed(ctx, user, sess, snapshot, snapshotAt, remote, standard, onAdded)
	return rss, standardfeed, errors.Join(rssErr, standardErr)
}

func (e Engine) reconcileRSS(
	ctx context.Context,
	user models.User,
	snapshot []models.Subscription,
	snapshotAt time.Time,
	remote []pdsSubscription,
	onAdded func(feedURL string),
) (*committed[models.Subscription], error) {
	local := filterSubscriptions(snapshot, isRSS)
	localByRkey := rkeySet(local)

	var rss []pdsSubscription
	for _, r := range remote {
		if r.Kind == kindRSS {
			rss = append(rss, r)
		}
	}
	canonicalByFeed := canonicalByKey(rss,
		func(r pdsSubscription) string { return r.FeedURL },
		func(r pdsSubscription) string { return r.Rkey })

	desired := make([]desiredRow, 0, len(canonicalByFeed))
	for _, r := range canonicalByFeed {
		_, existed := localByRkey[r.Rkey]
		feed := catalogFeed{URL: r.FeedURL, Kind: kindRSS, SiteURL: nilIfEmpty(r.SiteURL)}
		sub := subscriptionRow{
			userID:  user.ID,
			rkey:    r.Rkey,
			atURI:   r.URI,
			kind:    kindRSS,
			title:   nilIfEmpty(r.Title),
			primary: r.Primary,
			tags:    r.Tags,
			viaURI:  nilIfEmpty(r.ViaURI),
			viaCID:  nilIfEmpty(r.ViaCID),
		}
		desired = append(desired, desiredRow{rkey: r.Rkey, write: catalogThenSubscription(feed, sub, existed, onAdded)})
	}

	return reconcileCollection(ctx, e.transaction(), reconcilePass[models.Subscription]{
		collection:           "subscriptions.rss",
		snapshotAt:           snapshotAt,
		baseline:             local,
		updatedAtOf:          func(row models.Subscription) time.Time { return row.UpdatedAt },
		changedSinceSnapshot: subscriptionChangedSinceSnapshot,
		snapshot: func(ctx context.Context) ([]models.Subscription, error) {
			rows, err := readerSubscriptions(ctx, user.ID)
			return filterSubscriptions(rows, isRSS), err
		},
		rkeyOf:    func(row models.Subscription) string { return row.Rkey },
		desired:   desired,
		deleteRow: deleteSubscription(user.ID),
	})
}

func (e Engine) reconcileStandardfeed(
	ctx context.Context,
	user models.User,
	sess *atsession.Session,
	snapshot []models.Subscription,
	snapshotAt time.Time,
	morgen []pdsSubscription,
	standard []pdsStandardSubscription,
	onAdded func(feedURL string),
) (*committed[models.Subscription], error) {
	local := filterSubscriptions(snapshot, isStandardfeed)
	localByRkey := rkeySet(local)

	var sidecars []pdsSubscription
	for _, s := range morgen {
		if s.Kind == kindStandardfeed {
			sidecars = append(sidecars, s)
		}
	}
	sidecarByPub := newestSidecarByKey(sidecars,
		func(s pdsSubscription) string { return s.Publication },
		func(s pdsSubscription) string { return s.Rkey },
		func(kept, dropped pdsSubscription) {
			slog.WarnContext(ctx, "reconcile: duplicate sidecar for publication", "publication", kept.Publication, "kept", kept.Rkey, "dropped", dropped.Rkey)
		})

	canonicalByPub := canonicalByKey(standard,
		func(s pdsStandardSubscription) string { return s.Publication },
		func(s pdsStandardSubscription) string { return s.Rkey })

	desired := make([]desiredRow, 0, len(canonicalByPub))
	for _, canon := range canonicalByPub {
		_, existed := localByRkey[canon.Rkey]
		feed := catalogFeed{URL: canon.Publication, Kind: kindStandardfeed}
		sub := subscriptionRow{userID: user.ID, rkey: canon.Rkey, atURI: canon.URI, kind: kindStandardfeed}
		if sc, ok := sidecarByPub[canon.Publication]; ok {
			sub.title = nilIfEmpty(sc.Title)
			sub.primary = sc.Primary
			sub.tags = sc.Tags
			sub.viaURI, sub.viaCID = nilIfEmpty(sc.ViaURI), nilIfEmpty(sc.ViaCID)
			sub.sidecarRkey = &sc.Rkey
		}
		desired = append(desired, desiredRow{rkey: canon.Rkey, write: catalogThenSubscription(feed, sub, existed, onAdded)})
	}

	receipt, err := reconcileCollection(ctx, e.transaction(), reconcilePass[models.Subscription]{
		collection:           "subscriptions.standardfeed",
		snapshotAt:           snapshotAt,
		baseline:             local,
		updatedAtOf:          func(row models.Subscription) time.Time { return row.UpdatedAt },
		changedSinceSnapshot: subscriptionChangedSinceSnapshot,
		snapshot: func(ctx context.Context) ([]models.Subscription, error) {
			rows, err := readerSubscriptions(ctx, user.ID)
			return filterSubscriptions(rows, isStandardfeed), err
		},
		rkeyOf:    func(row models.Subscription) string { return row.Rkey },
		desired:   desired,
		deleteRow: deleteSubscription(user.ID),
	})
	if err != nil {
		slog.WarnContext(ctx, "reconcile: standardfeed transaction failed", "user", user.ID, "err", err)
	}

	sidecarCleanup(ctx, e.repo(), sess, lexicon.Subscription, sidecars,
		func(s pdsSubscription) string { return s.Publication },
		func(s pdsSubscription) string { return s.Rkey },
		canonicalByPub, sidecarByPub,
		func(rkey string, err error) {
			slog.WarnContext(ctx, "reconcile: sidecar cleanup failed", "rkey", rkey, "err", err)
		})
	return receipt, err
}

func catalogThenSubscription(feed catalogFeed, sub subscriptionRow, existed bool, onAdded func(feedURL string)) func(context.Context) error {
	return func(ctx context.Context) error {
		now := date.Now(ctx)
		feedID, err := upsertFeed(ctx, feed, now)
		if err != nil {
			return fmt.Errorf("catalog upsert %s: %w", feed.URL, err)
		}
		if !existed {
			onAdded(feed.URL)
		}
		_, err = db.Table("subscriptions").UpsertSet(ctx,
			[]db.Values{{
				"user_id":      sub.userID,
				"feed_id":      feedID,
				"rkey":         sub.rkey,
				"at_uri":       sub.atURI,
				"kind":         sub.kind,
				"sidecar_rkey": sub.sidecarRkey,
				"title":        sub.title,
				"is_primary":   sub.primary,
				"tags":         db.NewJSON(nonNilTags(sub.tags)),
				"via_uri":      sub.viaURI,
				"via_cid":      sub.viaCID,
				"created_at":   now,
				"updated_at":   now,
			}},
			[]string{"user_id", "rkey"},
			db.Values{
				"at_uri":       db.Excluded("at_uri"),
				"feed_id":      db.Excluded("feed_id"),
				"sidecar_rkey": db.Excluded("sidecar_rkey"),
				"title":        db.Excluded("title"),
				"is_primary":   db.Excluded("is_primary"),
				"tags":         db.Excluded("tags"),
				"via_uri":      db.Excluded("via_uri"),
				"via_cid":      db.Excluded("via_cid"),
				"updated_at":   db.Excluded("updated_at"),
			},
		)
		return err
	}
}

func readerSubscriptions(ctx context.Context, userID int64) ([]models.Subscription, error) {
	return model.Query[models.Subscription]().WhereEq("user_id", userID).Get(ctx)
}

func deleteSubscription(userID int64) func(ctx context.Context, rkey string) error {
	return func(ctx context.Context, rkey string) error {
		_, err := model.Query[models.Subscription]().WhereEq("user_id", userID).WhereEq("rkey", rkey).Delete(ctx)
		return err
	}
}

func rkeySet(rows []models.Subscription) map[string]struct{} {
	set := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		set[row.Rkey] = struct{}{}
	}
	return set
}

func subscriptionChangedSinceSnapshot(current, baseline models.Subscription) bool {
	return current.AtURI != baseline.AtURI || current.FeedID != baseline.FeedID || current.Kind != baseline.Kind ||
		current.IsPrimary != baseline.IsPrimary || !current.CreatedAt.Equal(baseline.CreatedAt) || !current.UpdatedAt.Equal(baseline.UpdatedAt) ||
		optionalStringChanged(current.SidecarRkey, baseline.SidecarRkey) || optionalStringChanged(current.Title, baseline.Title) ||
		optionalStringChanged(current.ViaURI, baseline.ViaURI) || optionalStringChanged(current.ViaCID, baseline.ViaCID) ||
		!slices.Equal(current.Tags.V, baseline.Tags.V)
}

func optionalStringChanged(current, baseline *string) bool {
	if current == nil || baseline == nil {
		return current != baseline
	}
	return *current != *baseline
}

func filterSubscriptions(snapshot []models.Subscription, keep func(models.Subscription) bool) []models.Subscription {
	out := make([]models.Subscription, 0, len(snapshot))
	for _, row := range snapshot {
		if keep(row) {
			out = append(out, row)
		}
	}
	return out
}

func isStandardfeed(row models.Subscription) bool { return row.Kind == kindStandardfeed }

func isRSS(row models.Subscription) bool { return !isStandardfeed(row) }

func nonNilTags(tags []string) []string {
	if tags == nil {
		return []string{}
	}
	return tags
}
