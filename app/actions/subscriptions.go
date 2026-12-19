package actions

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/url"
	"strings"
	"time"

	"github.com/bluesky-social/indigo/atproto/syntax"
	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/model"

	"app/atprepo"
	"app/atsession"
	"app/events"
	"app/feedfinder"
	"app/lexicon"
	"app/models"
	"app/oauth/scopes"
	"app/pds"
	"app/standardfeed"
)

var tids = syntax.NewTIDClock(uint(rand.IntN(1024)))

const upstreamPDSError = "upstream PDS error"

type NewSubscription struct {
	FeedURL     string
	Publication string
	Title       string
	SiteURL     string
	Primary     bool
	Tags        []string
	Via         *atprepo.RecordRef
}

type Subscribed struct {
	Rkey     string `json:"rkey"`
	FetchRun string `json:"fetchRun,omitempty"`
}

type SubscriptionChange struct {
	Title   *string
	Primary *bool
	Tags    *[]string
	FeedURL *string
}

type subscriptionRow struct {
	Rkey        string
	AtURI       string `db:"at_uri"`
	FeedID      int64
	FeedURL     string
	Kind        string
	SidecarRkey *string
	Title       *string
	IsPrimary   bool
	Tags        db.JSON[[]string]
	CreatedAt   time.Time
	SiteURL     *string
	ViaURI      *string `db:"via_uri"`
	ViaCID      *string `db:"via_cid"`
}

type createdSubscription struct {
	ref         *atprepo.RecordRef
	sidecarRkey *string
}

func Subscribe(ctx context.Context, reader *models.User, sess *atsession.Session, repo pds.Repo, in NewSubscription) (Subscribed, error) {
	in.FeedURL = strings.TrimSpace(in.FeedURL)
	in.Publication = strings.TrimSpace(in.Publication)
	if in.Publication != "" {
		if _, err := syntax.ParseATURI(in.Publication); err != nil {
			return Subscribed{}, invalid("publication", "publication must be an at:// URI")
		}
	}
	isStandard := in.Publication != ""
	if isStandard && !scopes.HasStandardSubscriptionWrite(sess) {
		return Subscribed{}, reauthRequired(reauthForSubscriptions)
	}

	now := date.Now(ctx).UTC()
	createdAt := now.Format(time.RFC3339)
	key, kind := in.FeedURL, KindRSS
	if isStandard {
		key, kind = in.Publication, KindStandard
	} else {
		key = preferHTTPS(ctx, key)[0]
	}

	existing, err := findSubscription(ctx, reader.ID, key)
	if err != nil {
		return Subscribed{}, err
	}
	if existing != nil {
		return Subscribed{Rkey: existing.Rkey}, nil
	}
	if err := rejectCrossKindSite(ctx, reader.ID, kind, sourceSiblingKey(kind, key, in.SiteURL)); err != nil {
		return Subscribed{}, err
	}

	tagList := normalizeTags(in.Tags)
	var commit func() (createdSubscription, error)
	if isStandard {
		commit, err = standardCommit(ctx, sess, repo, key, createdAt, &in, &tagList)
	} else {
		commit, err = rssCommit(ctx, sess, repo, key, createdAt, in, tagList)
	}
	if err != nil {
		return Subscribed{}, err
	}

	var feedID int64
	created, err := pds.CommitThenMirror(ctx, reader, "subscribe", commit, func(created createdSubscription) error {
		id, err := db.TransactionValue(ctx, func(ctx context.Context) (int64, error) {
			id, err := upsertFeed(ctx, key, kind, in.SiteURL, now)
			if err != nil {
				return 0, err
			}
			return id, upsertSubscription(ctx, models.Subscription{
				UserID:      reader.ID,
				FeedID:      id,
				Rkey:        atprepo.RkeyFromATURI(created.ref.URI),
				AtURI:       created.ref.URI,
				Kind:        kind,
				SidecarRkey: created.sidecarRkey,
				Title:       nilIfEmpty(in.Title),
				IsPrimary:   in.Primary,
				Tags:        db.NewJSON(tagList),
				ViaURI:      viaURI(in.Via),
				ViaCID:      viaCID(in.Via),
				CreatedAt:   now,
				UpdatedAt:   now,
			})
		})
		if err == nil {
			feedID = id
		}
		return err
	})
	if err != nil {
		return Subscribed{}, err
	}
	out := Subscribed{Rkey: atprepo.RkeyFromATURI(created.ref.URI)}
	if feedID != 0 {
		out.FetchRun = startFetch(ctx, reader.ID, feedID)
	}
	return out, nil
}

func rssCommit(ctx context.Context, sess *atsession.Session, repo pds.Repo, key, createdAt string, in NewSubscription, tagList []string) (func() (createdSubscription, error), error) {
	record := withVia(subscriptionRecord(sourceUnion(KindRSS, key, in.SiteURL), createdAt, in.Title, in.Primary, tagList), in.Via)
	if err := lexicon.ValidateRecord(lexicon.Subscription, record); err != nil {
		slog.WarnContext(ctx, "subscribe: record failed lexicon validation", "err", err)
		return nil, invalidRecord()
	}
	return func() (createdSubscription, error) {
		ref, err := repo.CreateRecord(ctx, sess, syntax.NSID(lexicon.Subscription), record)
		if err != nil {
			slog.WarnContext(ctx, "subscribe: PDS create failed", "err", err)
			return createdSubscription{}, upstream(upstreamPDSError)
		}
		return createdSubscription{ref: ref}, nil
	}, nil
}

func standardCommit(ctx context.Context, sess *atsession.Session, repo pds.Repo, publication, createdAt string, in *NewSubscription, tagList *[]string) (func() (createdSubscription, error), error) {
	customized := in.Title != "" || in.Primary || len(*tagList) > 0 || in.Via != nil
	sidecar := withVia(subscriptionRecord(sourceUnion(KindStandard, publication, ""), createdAt, in.Title, in.Primary, *tagList), in.Via)
	if customized {
		if err := lexicon.ValidateRecord(lexicon.Subscription, sidecar); err != nil {
			slog.WarnContext(ctx, "subscribe: sidecar failed lexicon validation", "err", err)
			return nil, invalidRecord()
		}
	}
	existence, adopted, err := preflightStandardSubscription(ctx, sess, repo, publication)
	if err != nil {
		return nil, err
	}
	return func() (createdSubscription, error) {
		var out createdSubscription
		if existence != nil {
			out.ref = &atprepo.RecordRef{URI: existence.URI, CID: existence.CID}
			if adopted != nil {
				out.sidecarRkey = new(atprepo.RkeyFromATURI(adopted.URI))
				in.Title, in.Primary, *tagList = sidecarMetadata(adopted.Value)
				return out, nil
			}
			if !customized {
				return out, nil
			}
			result, err := writeSidecarPair(ctx, sess, repo, sidecarWriteSpec{
				Sidecar:           sidecar,
				SidecarCollection: syntax.NSID(lexicon.Subscription),
				SidecarCreateRkey: syntax.RecordKey(tids.Next().String()),
				SidecarOp:         "subscribe: standard sidecar create failed",
			})
			out.sidecarRkey = &result.SidecarRkey
			return out, err
		}
		spec := sidecarWriteSpec{
			Existence:           map[string]any{"publication": publication, "createdAt": createdAt},
			ExistenceCollection: syntax.NSID(standardfeed.CollectionSubscription),
			ExistenceRkey:       syntax.RecordKey(tids.Next().String()),
			ExistenceOp:         "subscribe: standard record create failed",
		}
		if customized {
			spec.Sidecar = sidecar
			spec.SidecarCollection = syntax.NSID(lexicon.Subscription)
			spec.SidecarCreateRkey = syntax.RecordKey(tids.Next().String())
			spec.SidecarOp = "subscribe: atomic standard subscription and sidecar write failed"
		}
		result, err := writeSidecarPair(ctx, sess, repo, spec)
		out.ref = result.ExistenceRef
		if result.SidecarRkey != "" {
			out.sidecarRkey = &result.SidecarRkey
		}
		return out, err
	}, nil
}

func preflightStandardSubscription(ctx context.Context, sess *atsession.Session, repo pds.Repo, publication string) (*atprepo.ListedRecord, *atprepo.ListedRecord, error) {
	standard, err := repo.ListRecords(ctx, sess, syntax.NSID(standardfeed.CollectionSubscription))
	if err != nil {
		slog.WarnContext(ctx, "subscribe: standard record preflight failed", "err", err)
		return nil, nil, upstream(upstreamPDSError)
	}
	sidecars, err := repo.ListRecords(ctx, sess, syntax.NSID(lexicon.Subscription))
	if err != nil {
		slog.WarnContext(ctx, "subscribe: sidecar preflight failed", "err", err)
		return nil, nil, upstream(upstreamPDSError)
	}
	var existence *atprepo.ListedRecord
	for i := range standard {
		if standard[i].Value["publication"] != publication {
			continue
		}
		rkey := atprepo.RkeyFromATURI(standard[i].URI)
		if rkey == "" {
			slog.WarnContext(ctx, "subscribe: matching standard record had an invalid at-uri", "uri", standard[i].URI)
			return nil, nil, upstream(upstreamPDSError)
		}
		if existence == nil || rkey < atprepo.RkeyFromATURI(existence.URI) {
			existence = &standard[i]
		}
	}
	var sidecar *atprepo.ListedRecord
	for i := range sidecars {
		source, ok := sidecars[i].Value["source"].(map[string]any)
		if !ok || source["$type"] != lexicon.SourceStandard || source["publication"] != publication {
			continue
		}
		rkey := atprepo.RkeyFromATURI(sidecars[i].URI)
		if rkey == "" {
			slog.WarnContext(ctx, "subscribe: matching sidecar had an invalid at-uri", "uri", sidecars[i].URI)
			return nil, nil, upstream(upstreamPDSError)
		}
		if sidecar == nil || rkey > atprepo.RkeyFromATURI(sidecar.URI) {
			sidecar = &sidecars[i]
		}
	}
	return existence, sidecar, nil
}

func EditSubscription(ctx context.Context, reader *models.User, sess *atsession.Session, repo pds.Repo, rkey string, change SubscriptionChange) (string, error) {
	row, err := subscriptionByRkey(ctx, reader.ID, rkey)
	if err != nil {
		return "", err
	}
	if row == nil {
		return "", notFound()
	}
	if row.Kind == KindStandard && change.FeedURL != nil {
		return "", invalid("feedUrl", "feed URL cannot be changed for a publication source")
	}

	changed := false
	newTitle := row.Title
	if change.Title != nil {
		if deref(row.Title) != *change.Title {
			newTitle = nilIfEmpty(*change.Title)
			changed = true
		}
	}
	newPrimary := row.IsPrimary
	if change.Primary != nil && *change.Primary != row.IsPrimary {
		newPrimary = *change.Primary
		changed = true
	}
	newTags := row.Tags.V
	if newTags == nil {
		newTags = []string{}
	}
	if change.Tags != nil {
		if next := normalizeTags(*change.Tags); !equalTags(next, newTags) {
			newTags = next
			changed = true
		}
	}

	newFeedURL := row.FeedURL
	feedChanged := false
	if change.FeedURL != nil {
		if candidate := strings.TrimSpace(*change.FeedURL); candidate != "" && candidate != row.FeedURL {
			if !isWellFormedFeedURL(candidate) {
				return "", invalid("feedUrl", "invalid feed URL")
			}
			candidate = preferHTTPS(ctx, candidate)[0]
			other, err := subscriptionByFeedURL(ctx, reader.ID, candidate)
			if err != nil {
				return "", err
			}
			if other != nil && other.Rkey != rkey {
				return "", invalid("feedUrl", "already subscribed to that feed")
			}
			candidateSite, err := feedSiteURL(ctx, candidate)
			if err != nil {
				return "", err
			}
			if err := rejectCrossKindSite(ctx, reader.ID, KindRSS, rssSiblingKey(candidateSite, candidate)); err != nil {
				return "", err
			}
			newFeedURL = candidate
			feedChanged = true
			changed = true
		}
	}
	if !changed {
		return "", nil
	}

	now := date.Now(ctx).UTC()
	createdAt := row.CreatedAt.UTC().Format(time.RFC3339)
	if row.Kind == KindStandard {
		record := withVia(subscriptionRecord(sourceUnion(KindStandard, row.FeedURL, ""), createdAt, deref(newTitle), newPrimary, newTags), row.via())
		record["updatedAt"] = now.Format(time.RFC3339)
		if err := lexicon.ValidateRecord(lexicon.Subscription, record); err != nil {
			slog.WarnContext(ctx, "edit subscription: sidecar record failed lexicon validation", "err", err)
			return "", invalidRecord()
		}
		_, err := pds.CommitThenMirror(ctx, reader, "edit standard subscription", func() (sidecarWriteResult, error) {
			return writeSidecarPair(ctx, sess, repo, sidecarWriteSpec{
				Sidecar:             record,
				SidecarCollection:   syntax.NSID(lexicon.Subscription),
				ExistingSidecarRkey: deref(row.SidecarRkey),
				SidecarOp:           "edit subscription: PDS sidecar write failed",
			})
		}, func(result sidecarWriteResult) error {
			return db.Transaction(ctx, func(ctx context.Context) error {
				return updateSubscription(ctx, reader.ID, rkey, row.AtURI, row.FeedID, &result.SidecarRkey, newTitle, newPrimary, newTags, now)
			})
		})
		return "", err
	}

	siteURL, err := feedSiteURL(ctx, newFeedURL)
	if err != nil {
		return "", err
	}
	if channel := feedfinder.YouTubeChannelURL(newFeedURL); feedChanged && siteURL == "" && channel != "" && channel == feedfinder.YouTubeChannelURL(row.FeedURL) {
		siteURL = deref(row.SiteURL)
	}
	record := withVia(subscriptionRecord(sourceUnion(KindRSS, newFeedURL, siteURL), createdAt, deref(newTitle), newPrimary, newTags), row.via())
	record["updatedAt"] = now.Format(time.RFC3339)
	if err := lexicon.ValidateRecord(lexicon.Subscription, record); err != nil {
		slog.WarnContext(ctx, "edit subscription: record failed lexicon validation", "err", err)
		return "", invalidRecord()
	}
	feedID := row.FeedID
	_, err = pds.CommitThenMirror(ctx, reader, "edit subscription", func() (*atprepo.RecordRef, error) {
		ref, err := repo.PutRecord(ctx, sess, syntax.NSID(lexicon.Subscription), rkey, record)
		if err != nil {
			slog.WarnContext(ctx, "edit subscription: PDS put failed", "err", err)
			return nil, upstream(upstreamPDSError)
		}
		return ref, nil
	}, func(ref *atprepo.RecordRef) error {
		id, err := db.TransactionValue(ctx, func(ctx context.Context) (int64, error) {
			id := row.FeedID
			if feedChanged {
				var err error
				if id, err = upsertFeed(ctx, newFeedURL, KindRSS, siteURL, now); err != nil {
					return 0, err
				}
			}
			return id, updateSubscription(ctx, reader.ID, rkey, ref.URI, id, row.SidecarRkey, newTitle, newPrimary, newTags, now)
		})
		if err == nil {
			feedID = id
		}
		return err
	})
	if err != nil || !feedChanged || feedID == row.FeedID {
		return "", err
	}
	return startFetch(ctx, reader.ID, feedID), nil
}

func Unsubscribe(ctx context.Context, reader *models.User, sess *atsession.Session, repo pds.Repo, rkey string) error {
	row, err := subscriptionByRkey(ctx, reader.ID, rkey)
	if err != nil {
		return err
	}
	if row == nil {
		return notFound()
	}
	if row.Kind == KindStandard && !scopes.HasStandardSubscriptionWrite(sess) {
		return reauthRequired(reauthForSubscriptions)
	}
	_, err = pds.CommitThenMirror(ctx, reader, "unsubscribe", func() (struct{}, error) {
		if row.Kind == KindStandard {
			return struct{}{}, deleteStandardSubscription(ctx, sess, repo, row.FeedURL, deref(row.SidecarRkey))
		}
		if err := repo.DeleteRecord(ctx, sess, syntax.NSID(lexicon.Subscription), rkey); err != nil {
			slog.WarnContext(ctx, "unsubscribe: PDS delete failed", "err", err)
			return struct{}{}, upstream(upstreamPDSError)
		}
		return struct{}{}, nil
	}, func(struct{}) error {
		return db.Transaction(ctx, func(ctx context.Context) error {
			_, err := model.Query[models.Subscription]().WhereEq("user_id", reader.ID).WhereEq("rkey", rkey).Delete(ctx)
			return err
		})
	})
	if err != nil {
		return err
	}
	dropFromRecommendations(ctx, reader.ID, row.FeedURL)
	return nil
}

func subscriptionRecord(source map[string]any, createdAt, title string, primary bool, tagList []string) map[string]any {
	record := map[string]any{"source": source, "createdAt": createdAt}
	if title != "" {
		record["title"] = title
	}
	if primary {
		record["primary"] = true
	}
	if len(tagList) > 0 {
		record["tags"] = tagList
	}
	return record
}

func withVia(record map[string]any, via *atprepo.RecordRef) map[string]any {
	if via != nil {
		record["via"] = map[string]any{"uri": via.URI, "cid": via.CID}
	}
	return record
}

func viaURI(via *atprepo.RecordRef) *string {
	if via == nil {
		return nil
	}
	return &via.URI
}

func viaCID(via *atprepo.RecordRef) *string {
	if via == nil {
		return nil
	}
	return &via.CID
}

func (row subscriptionRow) via() *atprepo.RecordRef {
	if row.ViaURI == nil || row.ViaCID == nil {
		return nil
	}
	return &atprepo.RecordRef{URI: *row.ViaURI, CID: *row.ViaCID}
}

func sidecarMetadata(record map[string]any) (string, bool, []string) {
	title, _ := record["title"].(string)
	primary, _ := record["primary"].(bool)
	var rawTags []string
	switch values := record["tags"].(type) {
	case []string:
		rawTags = values
	case []any:
		for _, value := range values {
			if tag, ok := value.(string); ok {
				rawTags = append(rawTags, tag)
			}
		}
	}
	return title, primary, normalizeTags(rawTags)
}

func subscriptionsWithFeed(userID int64) *db.Query {
	return db.Table("subscriptions as s").
		Join("feeds as f", "f.id", "=", "s.feed_id").
		Select("s.rkey", "s.at_uri", "s.feed_id", "f.feed_url", "s.kind", "s.sidecar_rkey", "s.title", "s.is_primary", "s.tags", "s.created_at", "f.site_url", "s.via_uri", "s.via_cid").
		WhereEq("s.user_id", userID)
}

func subscriptionByRkey(ctx context.Context, userID int64, rkey string) (*subscriptionRow, error) {
	return optionalRow(subscriptionsWithFeed(userID).WhereEq("s.rkey", rkey).First[subscriptionRow](ctx))
}

func subscriptionByFeedURL(ctx context.Context, userID int64, feedURL string) (*subscriptionRow, error) {
	return optionalRow(subscriptionsWithFeed(userID).WhereEq("f.feed_url", feedURL).First[subscriptionRow](ctx))
}

func findSubscription(ctx context.Context, userID int64, key string) (*subscriptionRow, error) {
	keys := []string{key}
	for _, alias := range feedAliases(ctx, key) {
		if alias != key {
			keys = append(keys, alias)
		}
	}
	for _, k := range keys {
		row, err := subscriptionByFeedURL(ctx, userID, k)
		if row != nil || err != nil {
			return row, err
		}
	}
	return nil, nil
}

func optionalRow(row subscriptionRow, err error) (*subscriptionRow, error) {
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

type siteSubscription struct {
	Rkey         string
	Kind         string
	FeedURL      string
	Title        *string
	SiteURL      *string
	CatalogTitle *string
}

func subscriptionsWithSiteURL(ctx context.Context, userID int64) ([]siteSubscription, error) {
	return db.Table("subscriptions as s").
		Join("feeds as f", "f.id", "=", "s.feed_id").
		Select("s.rkey", "s.kind", "f.feed_url", "s.title", "f.site_url", "f.title as catalog_title").
		WhereEq("s.user_id", userID).
		Get[siteSubscription](ctx)
}

func rejectCrossKindSite(ctx context.Context, userID int64, kind, siteKey string) error {
	if siteKey == "" {
		return nil
	}
	subs, err := subscriptionsWithSiteURL(ctx, userID)
	if err != nil {
		return err
	}
	for _, s := range subs {
		if wireKind(s.Kind) != kind && sourceSiblingKey(s.Kind, s.FeedURL, deref(s.SiteURL)) == siteKey {
			return invalid("subscription", siteFollowedAsOtherKind)
		}
	}
	return nil
}

func feedSiteURL(ctx context.Context, feedURL string) (string, error) {
	site, err := db.Table("feeds").WhereEq("feed_url", feedURL).Value[*string](ctx, "site_url")
	if db.IsNotFound(err) {
		return "", nil
	}
	return deref(site), err
}

func upsertFeed(ctx context.Context, feedURL, kind, siteURL string, now time.Time) (int64, error) {
	_, err := db.Table("feeds").UpsertSet(ctx,
		[]db.Values{{
			"feed_url":   feedURL,
			"kind":       kind,
			"site_url":   nilIfEmpty(siteURL),
			"created_at": now,
			"updated_at": now,
		}},
		[]string{"feed_url"},
		db.Values{
			"site_url":    db.Raw("coalesce(nullif(?, ''), feeds.site_url)", db.Excluded("site_url")),
			"updated_at":  db.Excluded("updated_at"),
			"orphaned_at": nil,
		},
	)
	if err != nil {
		return 0, err
	}
	return db.Table("feeds").WhereEq("feed_url", feedURL).Value[int64](ctx, "id")
}

func upsertSubscription(ctx context.Context, sub models.Subscription) error {
	_, err := db.Table("subscriptions").UpsertSet(ctx,
		[]db.Values{{
			"user_id":      sub.UserID,
			"feed_id":      sub.FeedID,
			"rkey":         sub.Rkey,
			"at_uri":       sub.AtURI,
			"kind":         sub.Kind,
			"sidecar_rkey": sub.SidecarRkey,
			"title":        sub.Title,
			"is_primary":   sub.IsPrimary,
			"tags":         sub.Tags,
			"via_uri":      sub.ViaURI,
			"via_cid":      sub.ViaCID,
			"created_at":   sub.CreatedAt,
			"updated_at":   sub.UpdatedAt,
		}},
		[]string{"user_id", "rkey"},
		db.Values{
			"feed_id":      db.Excluded("feed_id"),
			"at_uri":       db.Excluded("at_uri"),
			"sidecar_rkey": db.Excluded("sidecar_rkey"),
			"title":        db.Excluded("title"),
			"is_primary":   db.Excluded("is_primary"),
			"tags":         db.Excluded("tags"),
			"updated_at":   db.Excluded("updated_at"),
		},
	)
	return err
}

func updateSubscription(ctx context.Context, userID int64, rkey, atURI string, feedID int64, sidecarRkey, title *string, primary bool, tagList []string, now time.Time) error {
	_, err := model.Query[models.Subscription]().WhereEq("user_id", userID).WhereEq("rkey", rkey).Update(ctx, db.Values{
		"at_uri":       atURI,
		"feed_id":      feedID,
		"sidecar_rkey": sidecarRkey,
		"title":        title,
		"is_primary":   primary,
		"tags":         db.NewJSON(tagList),
		"updated_at":   now,
	})
	return err
}

func startFetch(ctx context.Context, userID, feedID int64) string {
	run := models.SyncRun{UserID: &userID, FeedID: &feedID, Kind: models.SyncRunFetchFeed, StartedAt: date.Now(ctx).UTC()}
	if err := model.Create(ctx, &run); err != nil {
		laravel.Report(ctx, fmt.Errorf("fetch run not recorded; the next sync fetches the feed: %w", err))
		return ""
	}
	if err := event.Dispatch(ctx, events.FeedNeedsFetch{UserID: userID, FeedID: feedID, RunID: run.ID}); err != nil {
		laravel.Report(ctx, fmt.Errorf("fetch dispatch failed; the next sync fetches the feed: %w", err))
	}
	return run.ID
}

func isWellFormedFeedURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func equalTags(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
