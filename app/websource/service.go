package websource

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/rate"

	"app/backoff"
	"app/models"
	"app/postkey"
	"app/webfeed"
)

const (
	previewItems           = 10
	feedItems              = 20
	historyPolls           = 6
	maxExcerptRunes        = 280
	maxBackoff             = 24 * time.Hour
	modelRepairGap         = 24 * time.Hour
	checkEvery             = 7 * 24 * time.Hour
	checkRetry             = 24 * time.Hour
	keepRepairs            = 30 * 24 * time.Hour
	weeklyModelRepairs     = 3
	staleSetup             = 10 * time.Minute
	maxItems               = webfeed.MaxItems
	newSourcesPerReaderDay = 30
	setupSlots             = 2
	modelSpendWindow       = 24 * time.Hour
)

const SetupTimeout = 90 * time.Second

const ServedGrace = 30 * 24 * time.Hour

type Config struct {
	PublicBaseURL      string
	PollInterval       time.Duration
	ModelDailyUSD      float64
	GenerationsPerHour int
}

type Service struct {
	gen           Generator
	base          string
	interval      time.Duration
	backoff       backoff.Policy
	modelDailyUSD float64
	perHour       int
	setupTimeout  time.Duration
	slots         chan struct{}

	mu       sync.Mutex
	inflight map[int64]bool
}

func NewService(gen Generator, cfg Config) *Service {
	s := &Service{
		gen:           gen,
		base:          strings.TrimSuffix(cfg.PublicBaseURL, "/"),
		interval:      cfg.PollInterval,
		modelDailyUSD: cfg.ModelDailyUSD,
		perHour:       cfg.GenerationsPerHour,
		setupTimeout:  SetupTimeout,
		slots:         make(chan struct{}, setupSlots),
		inflight:      map[int64]bool{},
	}
	if cfg.PollInterval > 0 {
		s.backoff.Steps = backoff.Exponential(2*cfg.PollInterval, 2, maxBackoff)
	}
	return s
}

func (s *Service) Polling() bool { return s.gen != nil && s.interval > 0 }

func (s *Service) FeedURL(id string) string { return s.FeedURLPrefixes().Current + id }

type FeedPrefixes struct {
	Current string
	Legacy  string
}

func (s *Service) FeedURLPrefixes() FeedPrefixes {
	return FeedPrefixes{Current: s.base + feedPath, Legacy: s.base + legacyFeedPath}
}

func (s *Service) IDFromFeedURL(raw string) (string, bool) {
	u, err := url.Parse(raw)
	base, berr := url.Parse(s.base)
	if err != nil || berr != nil || base.Host == "" || !strings.EqualFold(u.Scheme, base.Scheme) || !strings.EqualFold(u.Host, base.Host) {
		return "", false
	}
	return feedID(u.Path)
}

func (s *Service) SameFeedURLs(raw string) []string {
	id, ok := s.IDFromFeedURL(raw)
	if !ok {
		return nil
	}
	p := s.FeedURLPrefixes()
	return []string{p.Current + id, p.Legacy + id}
}

func (s *Service) IsFeedURL(raw string) bool {
	_, ok := s.IDFromFeedURL(raw)
	return ok
}

func (s *Service) Create(ctx context.Context, userID int64, listingURL, anchorURL string) (Preview, error) {
	listing, err := parseHTTPURL(listingURL)
	if err != nil {
		return Preview{}, err
	}
	postkey.StripTracking(listing)
	if anchorURL != "" {
		anchor, err := parseHTTPURL(anchorURL)
		if err != nil {
			return Preview{}, err
		}
		if !sameSite(anchor.Hostname(), listing.Hostname()) {
			return Preview{}, fmt.Errorf("%w: anchor %q is not on %s", ErrInvalidURL, anchorURL, listing.Hostname())
		}
		anchorURL = anchor.String()
	}
	key := listingKey(listing)
	existing, err := offerByListingKey(ctx, key, now(ctx))
	switch {
	case err == nil:
		takesAnchor := Health(existing.Health) != HealthOK || Health(existing.SetupHealth) == HealthNeedsAttention
		if !takesAnchor {
			anchorURL = ""
		}
		if anchorURL != "" {
			return s.generate(ctx, userID, key, listing, anchorURL, existing, true)
		}
		if !s.staleUnsure(ctx, existing) {
			return s.preview(ctx, existing)
		}
		p, err := s.generate(ctx, userID, key, listing, "", existing, true)
		if err != nil {
			slog.InfoContext(ctx, "web source refresh skipped", "id", existing.ID, "err", err)
			return s.preview(ctx, existing)
		}
		return p, nil
	case !db.IsNotFound(err):
		return Preview{}, err
	}
	return s.generate(ctx, userID, key, listing, anchorURL, models.WebSource{}, false)
}

func (s *Service) generate(ctx context.Context, userID int64, key string, listing *url.URL, anchorURL string, existing models.WebSource, regenerate bool) (Preview, error) {
	if s.gen == nil {
		return Preview{}, ErrUnavailable
	}
	release, err := s.claimReader(userID)
	if err != nil {
		return Preview{}, err
	}
	defer release()
	if !regenerate {
		if err := underDailyCap(ctx, userID); err != nil {
			return Preview{}, err
		}
	}
	if err := s.allowGeneration(ctx, userID); err != nil {
		return Preview{}, err
	}

	setupCtx, cancel := context.WithTimeout(ctx, s.setupTimeout)
	defer cancel()
	var gen Generated
	if regenerate && anchorURL != "" {
		gen, key, listing, err = s.anchoredSetup(setupCtx, existing, key, listing, anchorURL)
	} else {
		gen, err = s.runSetup(setupCtx, listing.String(), anchorURL, true)
	}
	if err != nil {
		if regenerate {
			if merr := markSetupTried(context.WithoutCancel(ctx), existing.ID, now(ctx)); merr != nil {
				return Preview{}, errors.Join(err, merr)
			}
		}
		return Preview{}, err
	}
	if regenerate && anchorURL != "" {
		rejected, err := s.vetAnchor(setupCtx, userID, existing, gen)
		if err != nil {
			return Preview{}, err
		}
		if rejected != "" {
			slog.InfoContext(ctx, "web source anchor rejected", "id", existing.ID, "why", rejected)
			p, err := s.preview(ctx, existing)
			p.AnchorRejected = rejected
			return p, err
		}
	}
	setup, err := newSetupRow(key, listing, gen)
	if err != nil {
		return Preview{}, err
	}
	if anchorURL != "" {
		setup.anchoredBy = &userID
	}
	if regenerate {
		setup.replaces = existing.ID
	}
	id, kept, err := s.storeSetup(ctx, userID, setup)
	if err != nil {
		return Preview{}, err
	}
	row, err := findSource(ctx, id)
	if err != nil {
		return Preview{}, err
	}
	p, err := s.preview(ctx, row)
	if kept && anchorURL != "" {
		p.AnchorRejected = AnchorNoBetter
	}
	return p, err
}

func (s *Service) allowGeneration(ctx context.Context, userID int64) error {
	if s.perHour <= 0 {
		return nil
	}
	_, err := rate.Attempt(ctx, "web-source-generations:"+strconv.FormatInt(userID, 10), rate.PerHour(s.perHour))
	if limited, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
		return &RateLimitError{RetryAfter: limited.RetryAfter}
	}
	return err
}

func (s *Service) anchoredSetup(ctx context.Context, existing models.WebSource, key string, listing *url.URL, anchorURL string) (Generated, string, *url.URL, error) {
	if own, err := parseHTTPURL(existing.ListingURL); err == nil && existing.ListingKey != key {
		if gen, err := s.runSetup(ctx, own.String(), anchorURL, true); err == nil && gen.AnchorOnPage {
			return gen, existing.ListingKey, own, nil
		}
	}
	gen, err := s.runSetup(ctx, listing.String(), anchorURL, true)
	return gen, key, listing, err
}

type setupRow struct {
	key, pastedKey, listingURL, siteURL, title, recipe, cost string
	anchoredBy                                               *int64
	replaces                                                 string
	atSeq                                                    *int64
	gen                                                      Generated
}

func (s *Service) vetAnchor(ctx context.Context, userID int64, existing models.WebSource, gen Generated) (AnchorRejection, error) {
	followed, err := s.followedByOthers(ctx, existing.ID, userID)
	if err != nil || !followed {
		return "", err
	}
	if !gen.AnchorOnPage {
		return AnchorNotOnPage, nil
	}
	if !improves(gen.Health, existing) {
		return "", nil
	}
	if gen.Confirm == nil {
		return AnchorNotConfirmed, nil
	}
	if left, err := s.modelBudgetLeft(ctx); err != nil || !left {
		return AnchorNotConfirmed, err
	}
	c, err := gen.Confirm(ctx)
	if serr := recordModelSpend(ctx, "anchor_check", c.USD); serr != nil {
		return "", serr
	}
	if err != nil || !c.Agreed {
		slog.InfoContext(ctx, "web source anchor not confirmed", "id", existing.ID, "reason", c.Reason, "err", err)
		return AnchorNotConfirmed, nil
	}
	return "", nil
}

func (s *Service) followedByOthers(ctx context.Context, id string, userID int64) (bool, error) {
	p := s.FeedURLPrefixes()
	return db.Table("subscriptions as s").
		Join("feeds as f", "f.id", "=", "s.feed_id").
		WhereIn("f.feed_url", []string{p.Current + id, p.Legacy + id}).
		WhereNe("s.user_id", userID).
		Exists(ctx)
}

func newSetupRow(key string, listing *url.URL, gen Generated) (setupRow, error) {
	cost, err := json.Marshal(gen.Cost)
	if err != nil {
		return setupRow{}, err
	}
	ended := endedOn(listing, gen.ListingURL)
	row := setupRow{
		key: listingKey(ended), pastedKey: key, listingURL: ended.String(), recipe: string(gen.Recipe), cost: string(cost), gen: gen,
		title: strings.TrimSpace(gen.Title), siteURL: strings.TrimSpace(gen.SiteURL),
	}
	if row.recipe == "" {
		row.recipe = "{}"
	}
	if row.title == "" {
		row.title = strings.TrimPrefix(listing.Hostname(), "www.")
	}
	if row.siteURL == "" {
		row.siteURL = listing.Scheme + "://" + listing.Host + "/"
	}
	return row, nil
}

func endedOn(listing *url.URL, genListing string) *url.URL {
	u, err := parseHTTPURL(genListing)
	if err != nil || !sameSite(u.Hostname(), listing.Hostname()) || listingKey(u) == listingKey(listing) {
		return listing
	}
	postkey.StripTracking(u)
	return u
}

func (s *Service) storeSetup(ctx context.Context, userID int64, setup setupRow) (id string, kept bool, err error) {
	gen := setup.gen
	at := now(ctx)
	nextPoll := at.Add(s.interval)
	var anchoredAt *time.Time
	if setup.anchoredBy != nil {
		anchoredAt = &at
	}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := recordSpend(ctx, at, "setup", gen.Cost.USD); err != nil {
			return err
		}
		row, err := storedSource(ctx, setup)
		switch {
		case err == nil && row.ID != setup.replaces:
			id = row.ID
			return addAlias(ctx, setup.pastedKey, row)
		case err == nil:
			id = row.ID
			if setup.atSeq != nil && row.SetupSeq != *setup.atSeq {
				slog.InfoContext(ctx, "web source setup dropped; a newer setup replaced the source while it ran", "id", id)
				kept = true
				return nil
			}
			if !improves(gen.Health, row) {
				slog.InfoContext(ctx, "web source setup kept the old one", "id", id, "old", row.SetupHealth, "new", gen.Health)
				kept = true
				return markSetupTried(ctx, id, at)
			}
			if _, err := db.Table("web_sources").WhereEq("id", id).Update(ctx, db.Values{
				"listing_url": setup.listingURL, "site_url": setup.siteURL, "title": setup.title,
				"recipe": db.NewJSON(jsontext.Value(setup.recipe)), "health": string(gen.Health), "health_reason": gen.HealthReason,
				"setup_cost": db.NewJSON(jsontext.Value(setup.cost)), "updated_at": at, "setup_at": at,
				"setup_health": string(gen.Health), "setup_health_reason": gen.HealthReason, "setup_seq": db.Raw("setup_seq + 1"),
				"setup_tried_at": at, "next_poll_at": nextPoll, "last_polled_at": nil, "etag": nil, "last_modified": nil,
				"link_set_hash": nil, "consecutive_failures": 0, "last_checked_at": nil,
				"anchored_by_user_id": setup.anchoredBy, "anchored_at": anchoredAt, "offered_at": at,
			}); err != nil {
				return err
			}
			if err := rekey(ctx, row, setup.key); err != nil {
				return err
			}
			if _, err := db.Table("web_source_polls").WhereEq("web_source_id", id).Delete(ctx); err != nil {
				return err
			}
		case db.IsNotFound(err):
			if id, err = newID(); err != nil {
				return err
			}
			if err := db.Table("web_sources").Insert(ctx, db.Values{
				"id": id, "listing_key": setup.key, "listing_url": setup.listingURL, "site_url": setup.siteURL, "title": setup.title,
				"recipe": db.NewJSON(jsontext.Value(setup.recipe)), "health": string(gen.Health), "health_reason": gen.HealthReason,
				"setup_cost": db.NewJSON(jsontext.Value(setup.cost)), "created_by_user_id": userID, "created_at": at, "updated_at": at,
				"setup_at": at, "setup_health": string(gen.Health), "setup_health_reason": gen.HealthReason, "setup_tried_at": at,
				"next_poll_at": nextPoll, "anchored_by_user_id": setup.anchoredBy, "anchored_at": anchoredAt, "offered_at": at,
			}); err != nil {
				return err
			}
			if err := addAlias(ctx, setup.pastedKey, models.WebSource{ID: id, ListingKey: setup.key}); err != nil {
				return err
			}
		default:
			return err
		}
		items := dedupeItems(gen.Items)
		if err := insertItems(ctx, id, items, at, true); err != nil {
			return err
		}
		if gen.Health == HealthOK {
			return recordPoll(ctx, id, at, items, gen.Fingerprint)
		}
		return nil
	})
	return id, kept, err
}

func storedSource(ctx context.Context, setup setupRow) (models.WebSource, error) {
	if setup.replaces != "" {
		if row, err := findSource(ctx, setup.replaces); !db.IsNotFound(err) {
			return row, err
		}
	}
	row, err := sourceByKey(ctx, setup.pastedKey)
	if db.IsNotFound(err) && setup.key != setup.pastedKey {
		return sourceByKey(ctx, setup.key)
	}
	return row, err
}

func addAlias(ctx context.Context, key string, row models.WebSource) error {
	if key == row.ListingKey {
		return nil
	}
	_, err := db.Table("web_source_aliases").InsertOrIgnore(ctx, db.Values{"listing_key": key, "web_source_id": row.ID})
	return err
}

func rekey(ctx context.Context, row models.WebSource, key string) error {
	if key == row.ListingKey {
		return nil
	}
	switch owner, err := sourceByKey(ctx, key); {
	case err == nil && owner.ID != row.ID:
		slog.InfoContext(ctx, "web source keeps its key; another source has the listing its setup moved to", "id", row.ID, "other", owner.ID)
		return nil
	case err != nil && !db.IsNotFound(err):
		return err
	}
	if _, err := db.Table("web_source_aliases").WhereEq("listing_key", key).WhereEq("web_source_id", row.ID).Delete(ctx); err != nil {
		return err
	}
	if _, err := db.Table("web_sources").WhereEq("id", row.ID).Update(ctx, db.Values{"listing_key": key}); err != nil {
		return err
	}
	return addAlias(ctx, row.ListingKey, models.WebSource{ID: row.ID, ListingKey: key})
}

func (s *Service) runSetup(ctx context.Context, listingURL, anchorURL string, mayUseModel bool) (Generated, error) {
	select {
	case s.slots <- struct{}{}:
	case <-ctx.Done():
		return Generated{}, ErrBusy
	}
	defer func() { <-s.slots }()
	return s.setupInSlot(ctx, listingURL, anchorURL, mayUseModel)
}

func (s *Service) setupInSlot(ctx context.Context, listingURL, anchorURL string, mayUseModel bool) (Generated, error) {
	allowModel := false
	if mayUseModel {
		var err error
		if allowModel, err = s.modelBudgetLeft(ctx); err != nil {
			return Generated{}, err
		}
	}
	gen, err := s.gen.Setup(ctx, listingURL, anchorURL, allowModel)
	if err == nil && !gen.Health.valid() {
		err = fmt.Errorf("unknown health %q", gen.Health)
	}
	if err != nil {
		if serr := recordModelSpend(ctx, "setup", gen.Cost.USD); serr != nil {
			return Generated{}, errors.Join(fmt.Errorf("%w: %w", ErrGeneration, err), serr)
		}
		return Generated{}, fmt.Errorf("%w: %w", ErrGeneration, err)
	}
	return gen, nil
}

func (s *Service) claimReader(userID int64) (release func(), err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.inflight[userID] {
		return nil, ErrSetupInFlight
	}
	s.inflight[userID] = true
	return func() {
		s.mu.Lock()
		delete(s.inflight, userID)
		s.mu.Unlock()
	}, nil
}

func underDailyCap(ctx context.Context, userID int64) error {
	at := now(ctx)
	created, err := db.Table("web_sources").
		WhereEq("created_by_user_id", userID).
		WhereGt("created_at", at.Add(-24*time.Hour)).
		OrderBy("created_at").
		Limit(newSourcesPerReaderDay).
		Pluck[time.Time](ctx, "created_at")
	if err != nil {
		return err
	}
	if len(created) < newSourcesPerReaderDay {
		return nil
	}
	return &RateLimitError{RetryAfter: max(time.Second, created[0].Add(24*time.Hour).Sub(at))}
}

func (s *Service) modelBudgetLeft(ctx context.Context) (bool, error) {
	spent, err := ModelSpendSince(ctx, now(ctx).Add(-modelSpendWindow))
	if err != nil {
		return false, err
	}
	if spent >= s.modelDailyUSD {
		slog.WarnContext(ctx, "web model budget spent; setup and repair stay heuristic", "spent_usd", spent, "budget_usd", s.modelDailyUSD)
		return false, nil
	}
	return true, nil
}

func recordModelSpend(ctx context.Context, kind string, usd float64) error {
	if usd <= 0 {
		return nil
	}
	ctx = context.WithoutCancel(ctx)
	return db.Transaction(ctx, func(ctx context.Context) error { return recordSpend(ctx, now(ctx), kind, usd) })
}

func recordSpend(ctx context.Context, at time.Time, kind string, usd float64) error {
	if usd <= 0 {
		return nil
	}
	if err := db.Table("web_model_spend").Insert(ctx, db.Values{"spent_at": at, "kind": kind, "usd": usd}); err != nil {
		return err
	}
	_, err := db.Table("web_model_spend").WhereLt("spent_at", at.Add(-2*modelSpendWindow)).Delete(ctx)
	return err
}

func (s *Service) staleUnsure(ctx context.Context, row models.WebSource) bool {
	if Health(row.SetupHealth) == HealthOK {
		return false
	}
	return now(ctx).Sub(row.SetupTriedAt) >= staleSetup
}

func improves(next Health, row models.WebSource) bool {
	return next == HealthOK || (next.rank() > Health(row.SetupHealth).rank() && next.rank() > Health(row.Health).rank())
}

func (h Health) rank() int {
	switch h {
	case HealthOK:
		return 3
	case HealthNeedsAttention:
		return 2
	case HealthBlockedBySite:
		return 1
	}
	return 0
}

func (s *Service) preview(ctx context.Context, row models.WebSource) (Preview, error) {
	rows, err := feedRows(ctx, row.ID, previewItems)
	if err != nil {
		return Preview{}, err
	}
	count, err := db.Table("web_source_items").WhereEq("web_source_id", row.ID).Count(ctx)
	if err != nil {
		return Preview{}, err
	}
	items := make([]Item, 0, len(rows))
	for _, r := range rows {
		items = append(items, feedItem(r))
	}
	return Preview{Source: s.source(row), Items: items, ItemCount: count}, nil
}

func (s *Service) source(row models.WebSource) Source {
	return Source{
		ID: row.ID, FeedURL: s.FeedURL(row.ID), ListingURL: row.ListingURL, SiteURL: row.SiteURL, Title: row.Title,
		Health: Health(row.Health), HealthReason: row.HealthReason, NeedsAnchor: Health(row.SetupHealth) == HealthNeedsAttention,
	}
}

func findSource(ctx context.Context, id string) (models.WebSource, error) {
	return model.Find[models.WebSource](ctx, id)
}

func sourceByKey(ctx context.Context, key string) (models.WebSource, error) {
	return db.Table("web_sources as ws").
		LeftJoinOn("web_source_aliases as a", func(j *db.Query) *db.Query {
			return j.WhereColumn("a.web_source_id", "=", "ws.id").WhereEq("a.listing_key", key)
		}).
		Select("ws.*").
		WhereEq("ws.listing_key", key).
		OrWhere("a.listing_key", "<>", nil).
		OrderByRaw("a.listing_key is not null").
		First[models.WebSource](ctx)
}

func offerByListingKey(ctx context.Context, key string, at time.Time) (models.WebSource, error) {
	return db.Table("web_sources").
		WhereRaw(`id = COALESCE(
			(SELECT own.id FROM web_sources own WHERE own.listing_key = ?),
			(SELECT a.web_source_id FROM web_source_aliases a WHERE a.listing_key = ?))`, key, key).
		UpdateReturning[models.WebSource](ctx, db.Values{"offered_at": at})
}

func markSetupTried(ctx context.Context, id string, at time.Time) error {
	_, err := db.Table("web_sources").WhereEq("id", id).Update(ctx, db.Values{"setup_tried_at": at})
	return err
}

func dedupeItems(items []Item) []Item {
	seen := make(map[string]bool, len(items))
	out := make([]Item, 0, min(len(items), maxItems))
	for _, it := range items {
		if len(out) == maxItems {
			break
		}
		it.URL = strings.TrimSpace(it.URL)
		key := postkey.URL(it.URL)
		if seen[key] || !isWebLink(it.URL) {
			continue
		}
		seen[key] = true
		it.Title = strings.TrimSpace(it.Title)
		if it.Title == "" {
			it.Title = it.URL
		}
		out = append(out, it)
	}
	return out
}

func isWebLink(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil
}

func insertItems(ctx context.Context, sourceID string, items []Item, at time.Time, history bool) error {
	rows := make([]db.Values, len(items))
	for i, it := range items {
		var published *time.Time
		if !it.Date.IsZero() {
			d := it.Date.UTC().Truncate(time.Second)
			published = &d
		}
		rows[i] = db.Values{
			"web_source_id": sourceID, "url": it.URL, "title": it.Title, "published_at": published, "excerpt": excerpt(it.Excerpt),
			"first_seen_at": at, "history": history, "position": i,
		}
	}
	_, err := db.Table("web_source_items").InsertOrIgnore(ctx, rows...)
	return err
}

func recordPoll(ctx context.Context, sourceID string, at time.Time, items []Item, fp Fingerprint) error {
	urls := make([]string, len(items))
	titles := make([]string, len(items))
	for i, it := range items {
		urls[i], titles[i] = it.URL, it.Title
	}
	if err := db.Table("web_source_polls").Insert(ctx, db.Values{
		"web_source_id": sourceID, "polled_at": at, "item_count": len(items), "urls": db.NewJSON(urls), "titles": db.NewJSON(titles),
		"url_template": fp.URLTemplate, "date_frac": fp.DateFrac, "title_shape": fp.TitleShape,
	}); err != nil {
		return err
	}
	kept := db.Table("web_source_polls").Select("id").WhereEq("web_source_id", sourceID).OrderByDesc("id").Limit(historyPolls)
	_, err := db.Table("web_source_polls").WhereEq("web_source_id", sourceID).WhereNotIn("id", kept).Delete(ctx)
	return err
}

func feedRows(ctx context.Context, sourceID string, limit int) ([]models.WebSourceItem, error) {
	const shown = "COALESCE(published_at, CASE WHEN NOT history THEN first_seen_at END)"
	return model.Query[models.WebSourceItem]().
		WhereEq("web_source_id", sourceID).
		OrderByRaw(shown + " IS NULL").
		OrderByRaw(shown + " DESC").
		OrderByDesc("first_seen_at").
		OrderBy("position").
		Limit(limit).
		Get(ctx)
}

func feedItem(r models.WebSourceItem) Item {
	it := Item{URL: r.URL, Title: r.Title, Excerpt: r.Excerpt}
	switch {
	case r.PublishedAt != nil:
		it.Date = r.PublishedAt.UTC()
	case !r.History:
		it.Date = r.FirstSeenAt.UTC()
	}
	return it
}

func excerpt(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if len(runes) <= maxExcerptRunes {
		return s
	}
	cut := string(runes[:maxExcerptRunes])
	if i := strings.LastIndexByte(cut, ' '); i > 0 {
		cut = cut[:i]
	}
	return cut + "…"
}

func parseHTTPURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidURL, err)
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return nil, fmt.Errorf("%w: %q", ErrInvalidURL, raw)
	}
	u.Host = strings.ToLower(u.Host)
	u.Fragment, u.RawFragment = "", ""
	return u, nil
}

func listingKey(u *url.URL) string {
	c := *u
	postkey.StripTracking(&c)
	return postkey.FromURL(&c)
}

func sameSite(a, b string) bool {
	a, b = strings.TrimPrefix(strings.ToLower(a), "www."), strings.TrimPrefix(strings.ToLower(b), "www.")
	return a == b || strings.HasSuffix(a, "."+b) || strings.HasSuffix(b, "."+a)
}

func newID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)), nil
}

func (h Health) valid() bool {
	switch h {
	case HealthOK, HealthNeedsAttention, HealthBlockedBySite, HealthBroken:
		return true
	}
	return false
}

func now(ctx context.Context) time.Time { return date.Now(ctx).UTC().Truncate(time.Second) }
