package actions

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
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
	"app/pds"
	"app/profiles"
	"app/services"
)

const recommendationReadersShownFrom = 10

type Recommendations struct {
	DID         string              `json:"did"`
	Handle      string              `json:"handle"`
	Name        string              `json:"name,omitempty"`
	Description string              `json:"description,omitempty"`
	DisplayName string              `json:"displayName,omitempty"`
	Avatar      string              `json:"avatar,omitempty"`
	Readers     int                 `json:"readers,omitzero"`
	Sources     []RecommendedSource `json:"sources"`
}

type RecommendedSource struct {
	Key             string `json:"key"`
	Kind            string `json:"kind"`
	Title           string `json:"title"`
	FeedURL         string `json:"feedUrl,omitempty"`
	SiteURL         string `json:"siteUrl,omitempty"`
	FaviconURL      string `json:"faviconUrl,omitempty"`
	Frequency       string `json:"frequency,omitempty"`
	TotalEntries    int64  `json:"totalEntries"`
	LastPublishedAt string `json:"lastPublishedAt,omitempty"`
	Following       bool   `json:"following"`
	givenTitle      string
}

type published struct {
	curator    models.User
	collection models.Collection
	sources    []RecommendedSource
}

func PublishedRecommendations(ctx context.Context, did string, viewer *models.User) (*Recommendations, error) {
	found, err := publishedCollection(ctx, did)
	if found == nil || err != nil {
		return nil, err
	}
	if viewer != nil {
		if err := markFollowing(ctx, viewer.ID, found.sources); err != nil {
			return nil, err
		}
	}
	readers, err := model.Query[models.Subscription]().WhereEq("via_uri", found.collection.AtURI).CountDistinct(ctx, "user_id")
	if err != nil {
		return nil, err
	}
	if readers < recommendationReadersShownFrom {
		readers = 0
	}
	out := &Recommendations{
		DID:         did,
		Handle:      deref(found.curator.Handle),
		Name:        deref(found.collection.Name),
		Description: deref(found.collection.Description),
		Readers:     readers,
		Sources:     found.sources,
	}
	profile, err := services.From(ctx).Profiles.Get(ctx, syntax.DID(did))
	if err != nil {
		slog.WarnContext(ctx, "recommendations: curator profile unavailable, showing the stored handle", "did", did, "err", err)
		return out, nil
	}
	out.Handle, out.DisplayName = profile.Handle, deref(profile.DisplayName)
	if cid := profiles.AvatarCID(profile); cid != "" {
		out.Avatar = RecommendationsAvatarPath(did, cid)
	}
	return out, nil
}

func RecommendationsAvatarPath(did, cid string) string {
	return "/user/" + did + "/avatar/" + cid
}

func HasPublishedRecommendations(ctx context.Context, did string) (bool, error) {
	found, err := publishedCollection(ctx, did)
	return found != nil, err
}

func PublishedRecommendationsDID(ctx context.Context, handle string) (string, error) {
	dids, err := db.Table("users").
		Join("collections", "collections.user_id", "=", "users.id").
		WhereEq("users.handle", strings.ToLower(handle)).
		WhereEq("collections.rkey", lexicon.OwnCollection).
		WhereNull("collections.hidden_at").
		Pluck[string](ctx, "users.did")
	if err != nil || len(dids) != 1 {
		return "", err
	}
	if found, err := publishedCollection(ctx, dids[0]); found == nil || err != nil {
		return "", err
	}
	return dids[0], nil
}

func RecommendationOutlines(ctx context.Context, did string) (title string, sources []PublicSource, ok bool, err error) {
	found, err := publishedCollection(ctx, did)
	if found == nil || err != nil {
		return "", nil, false, err
	}
	sources = make([]PublicSource, 0, len(found.sources))
	for _, s := range found.sources {
		public := PublicSource{Title: s.Title, Kind: s.Kind, FeedURL: s.FeedURL, SiteURL: s.SiteURL, Tags: []string{}}
		if s.Kind == KindStandard {
			public.FeedURL, public.Publication = "", s.Key
		}
		sources = append(sources, public)
	}
	return outlinesTitle(found), sources, true, nil
}

func outlinesTitle(found *published) string {
	if found.collection.Name != nil {
		return *found.collection.Name + " on Morgenblau"
	}
	if found.curator.Handle != nil {
		return "@" + *found.curator.Handle + "’s recommendations on Morgenblau"
	}
	return "Recommendations on Morgenblau"
}

type FollowedRecommendations struct {
	Followed int      `json:"followed"`
	Failed   []string `json:"failed"`
}

func FollowRecommendations(ctx context.Context, reader *models.User, sess *atsession.Session, repo pds.Repo, did string, keys []string) (FollowedRecommendations, error) {
	found, err := publishedCollection(ctx, did)
	if err != nil {
		return FollowedRecommendations{}, err
	}
	if found == nil {
		return FollowedRecommendations{}, notFound()
	}
	var chosen []RecommendedSource
	for _, s := range found.sources {
		if slices.Contains(keys, s.Key) {
			chosen = append(chosen, s)
		}
	}
	if len(chosen) == 0 {
		return FollowedRecommendations{}, invalid("sources", "Those sources aren’t in this list anymore.")
	}
	via := &atprepo.RecordRef{URI: found.collection.AtURI, CID: found.collection.CID}
	ctx = pds.WithBudgetOf(ctx, int64(len(chosen)))
	out := FollowedRecommendations{Failed: []string{}}
	for _, s := range chosen {
		in := NewSubscription{Title: s.givenTitle, SiteURL: s.SiteURL, Via: via}
		if s.Kind == KindStandard {
			in.Publication = s.Key
		} else {
			in.FeedURL = s.Key
		}
		if _, err := Subscribe(ctx, reader, sess, repo, in); err != nil {
			if len(chosen) == 1 {
				return out, err
			}
			slog.WarnContext(ctx, "recommendations: follow failed", "source", s.Key, "err", err)
			out.Failed = append(out.Failed, s.Title)
			continue
		}
		out.Followed++
	}
	return out, nil
}

func publishedCollection(ctx context.Context, did string) (*published, error) {
	curator, err := model.Query[models.User]().WhereEq("did", did).First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	collection, err := model.Query[models.Collection]().
		WhereEq("user_id", curator.ID).
		WhereEq("rkey", lexicon.OwnCollection).
		WhereNull("hidden_at").
		First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	sources, err := recommendedSources(ctx, curator.ID, collection.Items.V)
	if err != nil || len(sources) == 0 {
		return nil, err
	}
	return &published{curator: curator, collection: collection, sources: sources}, nil
}

func recommendedSources(ctx context.Context, curatorID int64, items []models.CollectionItem) ([]RecommendedSource, error) {
	now := date.Now(ctx).UTC()
	rows, err := db.Select[sourceRow](ctx, sourceSelect+`
WHERE s.user_id = ?`, append(sourceArgs(ctx, now), curatorID)...)
	if err != nil {
		return nil, err
	}
	out := make([]RecommendedSource, 0, len(items))
	for _, item := range items {
		i := slices.IndexFunc(rows, func(row sourceRow) bool { return feedfinder.SameFeedURL(row.FeedURL, item.Key) })
		if i < 0 || slices.ContainsFunc(out, func(s RecommendedSource) bool { return s.Key == rows[i].FeedURL }) {
			continue
		}
		row := rows[i]
		source := row.source(now, false)
		s := RecommendedSource{
			Key:             row.FeedURL,
			Kind:            source.Kind,
			Title:           cmp.Or(item.Title, source.Title, source.SiteURL, row.FeedURL),
			SiteURL:         source.SiteURL,
			FaviconURL:      source.FaviconURL,
			Frequency:       source.Frequency,
			TotalEntries:    row.TotalEntries,
			LastPublishedAt: source.LastPublishedAt,
			givenTitle:      cmp.Or(item.Title, source.Title),
		}
		if s.Kind != KindStandard {
			s.FeedURL = row.FeedURL
			if feedfinder.IsYouTubeFeedURL(row.FeedURL) {
				s.Kind = PublicKindYouTube
			}
		}
		out = append(out, s)
	}
	slices.SortStableFunc(out, func(a, b RecommendedSource) int {
		return cmp.Compare(foldASCII(a.Title), foldASCII(b.Title))
	})
	return out, nil
}

func markFollowing(ctx context.Context, readerID int64, sources []RecommendedSource) error {
	followed, err := db.Table("subscriptions as s").
		Join("feeds as f", "f.id", "=", "s.feed_id").
		WhereEq("s.user_id", readerID).
		Pluck[string](ctx, "f.feed_url")
	if err != nil {
		return err
	}
	for i := range sources {
		sources[i].Following = slices.ContainsFunc(followed, func(feedURL string) bool { return feedfinder.SameFeedURL(feedURL, sources[i].Key) })
	}
	return nil
}

func dropFromRecommendations(ctx context.Context, readerID int64, feedURL string) {
	collection, err := model.Query[models.Collection]().WhereEq("user_id", readerID).WhereEq("rkey", lexicon.OwnCollection).First(ctx)
	if db.IsNotFound(err) {
		return
	}
	if err != nil {
		laravel.Report(ctx, fmt.Errorf("check recommendations for an unfollowed source; the next sync drops it: %w", err))
		return
	}
	if !slices.ContainsFunc(collection.Items.V, func(item models.CollectionItem) bool { return feedfinder.SameFeedURL(feedURL, item.Key) }) {
		return
	}
	if err := event.Dispatch(ctx, events.ReaderNeedsSync{UserID: readerID, Trigger: events.SyncRepair}); err != nil {
		laravel.Report(ctx, fmt.Errorf("ask for the sync that drops an unfollowed source from recommendations; the next sync drops it: %w", err))
	}
}

func IsRecommendedBy(ctx context.Context, did string) (func(PublicSource) bool, error) {
	collection, err := model.Query[models.Collection]().
		Join("users", "users.id", "=", "collections.user_id").
		WhereEq("users.did", did).
		WhereEq("collections.rkey", lexicon.OwnCollection).
		WhereNull("collections.hidden_at").
		First(ctx)
	if db.IsNotFound(err) {
		return func(PublicSource) bool { return false }, nil
	}
	if err != nil {
		return nil, err
	}
	return func(s PublicSource) bool {
		key := cmp.Or(s.FeedURL, s.Publication)
		return slices.ContainsFunc(collection.Items.V, func(item models.CollectionItem) bool { return feedfinder.SameFeedURL(key, item.Key) })
	}, nil
}

type RecommendationsDraft struct {
	Name        string   `json:"name,omitempty"`
	Description string   `json:"description,omitempty"`
	Selected    []string `json:"selected"`
	Published   bool     `json:"published"`
}

func DraftRecommendations(ctx context.Context, readerID int64) (RecommendationsDraft, error) {
	draft := RecommendationsDraft{Selected: []string{}}
	collection, err := model.Query[models.Collection]().WhereEq("user_id", readerID).WhereEq("rkey", lexicon.OwnCollection).First(ctx)
	if db.IsNotFound(err) {
		return draft, nil
	}
	if err != nil {
		return draft, err
	}
	followed, err := db.Table("subscriptions as s").
		Join("feeds as f", "f.id", "=", "s.feed_id").
		WhereEq("s.user_id", readerID).
		Pluck[string](ctx, "f.feed_url")
	if err != nil {
		return draft, err
	}
	for _, item := range collection.Items.V {
		i := slices.IndexFunc(followed, func(feedURL string) bool { return feedfinder.SameFeedURL(feedURL, item.Key) })
		if i >= 0 && !slices.Contains(draft.Selected, followed[i]) {
			draft.Selected = append(draft.Selected, followed[i])
		}
	}
	draft.Name, draft.Description = deref(collection.Name), deref(collection.Description)
	draft.Published = collection.HiddenAt == nil && len(draft.Selected) > 0
	return draft, nil
}

type RecommendationsEdit struct {
	Name        string
	Description string
	Sources     []string
}

func SaveRecommendations(ctx context.Context, reader *models.User, sess *atsession.Session, repo pds.Repo, edit RecommendationsEdit) error {
	followed, err := Sources(ctx, reader.ID)
	if err != nil {
		return err
	}
	var chosen []Source
	for _, key := range edit.Sources {
		i := slices.IndexFunc(followed, func(s Source) bool { return s.FeedURL == key })
		if i < 0 {
			return invalid("sources", "You no longer follow one of these sources. Reload the page and try again.")
		}
		if !slices.ContainsFunc(chosen, func(s Source) bool { return s.FeedURL == key }) {
			chosen = append(chosen, followed[i])
		}
	}
	createdAt := date.Now(ctx).UTC()
	existing, err := model.Query[models.Collection]().WhereEq("user_id", reader.ID).WhereEq("rkey", lexicon.OwnCollection).First(ctx)
	if err == nil {
		createdAt = existing.CreatedAt.UTC()
	} else if !db.IsNotFound(err) {
		return err
	}
	record, items := collectionRecord(edit, chosen, createdAt)
	if err := lexicon.ValidateRecord(lexicon.Collection, record); err != nil {
		slog.WarnContext(ctx, "save recommendations: record failed lexicon validation", "err", err)
		return invalidRecord()
	}
	_, err = pds.CommitThenMirror(ctx, reader, "save recommendations", func() (*atprepo.RecordRef, error) {
		ref, err := repo.PutRecord(ctx, sess, syntax.NSID(lexicon.Collection), lexicon.OwnCollection, record)
		if err != nil {
			slog.WarnContext(ctx, "save recommendations: PDS put failed", "err", err)
			if atprepo.SpaceAccessMissing(err) {
				return nil, reauthRequired("Sign in again to publish your Recommendations.")
			}
			return nil, upstream(upstreamPDSError)
		}
		return ref, nil
	}, func(ref *atprepo.RecordRef) error {
		now := date.Now(ctx)
		_, err := db.Table("collections").UpsertSet(ctx, []db.Values{{
			"user_id":     reader.ID,
			"rkey":        lexicon.OwnCollection,
			"at_uri":      ref.URI,
			"cid":         ref.CID,
			"name":        nilIfEmpty(strings.TrimSpace(edit.Name)),
			"description": nilIfEmpty(strings.TrimSpace(edit.Description)),
			"items":       db.NewJSON(items),
			"created_at":  now,
			"updated_at":  now,
		}}, []string{"user_id", "rkey"}, db.Values{
			"at_uri":      db.Excluded("at_uri"),
			"cid":         db.Excluded("cid"),
			"name":        db.Excluded("name"),
			"description": db.Excluded("description"),
			"items":       db.Excluded("items"),
			"updated_at":  db.Excluded("updated_at"),
		})
		return err
	})
	return err
}

func collectionRecord(edit RecommendationsEdit, chosen []Source, createdAt time.Time) (map[string]any, []models.CollectionItem) {
	listed := make([]any, 0, len(chosen))
	items := make([]models.CollectionItem, 0, len(chosen))
	for _, s := range chosen {
		entry := map[string]any{"source": sourceUnion(s.Kind, s.FeedURL, s.SiteURL)}
		if s.Title != "" {
			entry["title"] = s.Title
		}
		listed = append(listed, entry)
		items = append(items, models.CollectionItem{Kind: s.Kind, Key: s.FeedURL, SiteURL: s.SiteURL, Title: s.Title})
	}
	record := map[string]any{"items": listed, "createdAt": createdAt.Format(time.RFC3339)}
	if name := strings.TrimSpace(edit.Name); name != "" {
		record["name"] = name
	}
	if description := strings.TrimSpace(edit.Description); description != "" {
		record["description"] = description
	}
	return record, items
}
