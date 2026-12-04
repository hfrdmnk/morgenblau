package websource

import (
	"context"
	"log/slog"
	"time"

	"go.laravel.com/db"

	"app/models"
	"app/postkey"
	"app/webfeed"
)

const PollsPerWake = 50 * 120

type DuePoll struct {
	SourceID     string
	CheckSection bool
}

func (s *Service) DuePolls(ctx context.Context) ([]DuePoll, error) {
	if !s.Polling() {
		return nil, nil
	}
	due, err := s.dueSources(ctx).
		OrderBy("next_poll_at").OrderBy("id").
		Limit(PollsPerWake).
		Get[models.WebSource](ctx)
	if err != nil {
		return nil, err
	}
	polls, checks := make([]DuePoll, len(due)), 0
	for i, src := range due {
		polls[i].SourceID = src.ID
		if checks < sectionChecksPerSweep && needsSectionCheck(src) {
			checks++
			polls[i].CheckSection = true
		}
	}
	return polls, nil
}

func (s *Service) dueSources(ctx context.Context) *db.Query {
	at := now(ctx)
	return db.Table("web_sources as ws").
		Select("ws.*").
		WhereIn("ws.setup_health", []string{string(HealthOK), string(HealthNeedsAttention)}).
		WhereNotNull("ws.next_poll_at").
		WhereLe("ws.next_poll_at", at).
		WhereGroup(func(q *db.Query) *db.Query {
			return q.WhereExists(s.subscribedTo("ws.id")).OrWhereGt("ws.served_at", at.Add(-ServedGrace))
		})
}

func (s *Service) subscribedTo(idColumn string) *db.Query {
	p := s.FeedURLPrefixes()
	return db.Table("subscriptions as us").
		Join("feeds as uf", "uf.id", "=", "us.feed_id").
		WhereRaw("uf.feed_url IN (? || "+idColumn+", ? || "+idColumn+")", p.Current, p.Legacy)
}

func (s *Service) Poll(ctx context.Context, sourceID string, checkSection bool) error {
	if !s.Polling() {
		return ErrUnavailable
	}
	src, err := s.dueSources(ctx).WhereEq("ws.id", sourceID).First[models.WebSource](ctx)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := s.pollOne(ctx, src); err != nil {
		return err
	}
	if checkSection && needsSectionCheck(src) {
		if err := s.checkSection(ctx, src); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			slog.InfoContext(ctx, "web source section check left for a later sweep", "id", src.ID, "err", err)
		}
	}
	return nil
}

func (s *Service) pollOne(ctx context.Context, src models.WebSource) error {
	at := now(ctx)
	prev, err := s.pollState(ctx, src, at)
	if err != nil {
		return err
	}
	out, err := s.gen.Poll(ctx, src.Recipe.V, prev)
	if err != nil {
		if ctx.Err() != nil {
			if r := out.Repair; r != nil {
				if serr := recordModelSpend(ctx, "repair", r.USD); serr != nil {
					slog.WarnContext(ctx, "web source repair spend", "id", src.ID, "err", serr)
				}
			}
			return ctx.Err()
		}
		slog.WarnContext(ctx, "web source poll failed", "id", src.ID, "err", err)
		out = PollOutcome{Verdict: VerdictBroken, Reason: "the site could not be reached"}
	}

	if prev.WeeklyAlarm && out.Verdict == VerdictOK && !out.Checked && !answersAlarm(out.Repair) {
		out = PollOutcome{Verdict: VerdictSuspect, Reason: src.HealthReason, Repair: out.Repair}
	}
	update, publish := s.pollUpdate(src, out, at)
	return s.storePoll(ctx, src, out, update, publish, at)
}

func (s *Service) pollUpdate(src models.WebSource, out PollOutcome, at time.Time) (update db.Values, publish bool) {
	update = db.Values{
		"recipe": src.Recipe, "last_polled_at": at, "updated_at": at,
		"etag": src.Etag, "last_modified": src.LastModified, "link_set_hash": src.LinkSetHash,
		"consecutive_failures": 0,
	}
	if out.Checked {
		update["last_checked_at"] = at
	}
	health, reason := "", ""
	switch out.Verdict {
	case VerdictOK:
		health, reason = string(HealthOK), ""
		update["next_poll_at"] = at.Add(s.interval)
		update["etag"] = orKeep(out.ETag, src.Etag)
		update["last_modified"] = orKeep(out.LastModified, src.LastModified)
		update["link_set_hash"] = orKeep(out.LinkSetHash, src.LinkSetHash)
		if len(out.Recipe) > 0 {
			update["recipe"] = db.NewJSON(out.Recipe)
		}
		publish = !out.NotModified
	case VerdictSuspect:
		health, reason = string(HealthNeedsAttention), out.Reason
		update["next_poll_at"] = at.Add(s.interval)
	default:
		health, reason = string(HealthBroken), out.Reason
		if out.Blocked {
			health = string(HealthBlockedBySite)
		}
		failures := src.ConsecutiveFailures + 1
		update["consecutive_failures"] = failures
		update["next_poll_at"] = at.Add(s.backoff.Delay(int(failures)))
	}
	if out.Verdict != VerdictBroken && Health(src.SetupHealth) != HealthOK {
		health, reason = src.SetupHealth, src.SetupHealthReason
	}
	update["health"], update["health_reason"] = health, reason
	return update, publish
}

func (s *Service) storePoll(ctx context.Context, src models.WebSource, out PollOutcome, update db.Values, publish bool, at time.Time) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := recordSpend(ctx, at, "check", out.CheckUSD); err != nil {
			return err
		}
		if r := out.Repair; r != nil {
			if err := recordSpend(ctx, at, "repair", r.USD); err != nil {
				return err
			}
		}
		if r := out.Repair; r != nil && r.UsedModel {
			n, err := modelRepairs(src.ID).WhereGe("attempted_at", at.Add(-checkEvery)).Count(ctx)
			if err != nil {
				return err
			}
			if n+1 > weeklyModelRepairs {
				slog.WarnContext(ctx, "web source repair budget exceeded", "id", src.ID, "model_repairs_7d", n+1, "listing", src.ListingURL)
				update["health_reason"] = joinReasons(update["health_reason"].(string), "the page changed often this week")
			}
		}
		updated, err := db.Table("web_sources").WhereEq("id", src.ID).WhereEq("setup_seq", src.SetupSeq).Update(ctx, update)
		if err != nil {
			return err
		}
		if updated == 0 {
			slog.InfoContext(ctx, "web source poll dropped; a new setup replaced the source while it ran", "id", src.ID)
			return nil
		}
		if r := out.Repair; r != nil {
			if err := db.Table("web_source_repairs").Insert(ctx, db.Values{
				"web_source_id": src.ID, "attempted_at": at, "cause": string(r.Cause), "outcome": string(r.Outcome),
				"step": r.Step, "rule": r.Rule, "reason": r.Reason, "used_model": r.UsedModel, "usd": r.USD,
			}); err != nil {
				return err
			}
			if _, err := db.Table("web_source_repairs").WhereEq("web_source_id", src.ID).WhereLt("attempted_at", at.Add(-keepRepairs)).Delete(ctx); err != nil {
				return err
			}
		}
		if !publish {
			return nil
		}
		items := dedupeItems(out.Items)
		fresh, moved, err := unpublished(ctx, src.ID, items)
		if err != nil {
			return err
		}
		if err := insertItems(ctx, src.ID, fresh, at, false); err != nil {
			return err
		}
		if err := insertItems(ctx, src.ID, moved, at, true); err != nil {
			return err
		}
		return recordPoll(ctx, src.ID, at, items, out.Fingerprint)
	})
}

func modelRepairs(sourceID string) *db.Query {
	return db.Table("web_source_repairs").WhereEq("web_source_id", sourceID).WhereEq("used_model", true)
}

func answersAlarm(r *RepairReport) bool {
	return r != nil && r.Cause == RepairCauseWeeklyCheck && r.Outcome == RepairAccepted
}

func joinReasons(a, b string) string {
	if a == "" {
		return b
	}
	return a + "; " + b
}

func recentPolls(ctx context.Context, sourceID string) ([]models.WebSourcePoll, error) {
	return db.Table("web_source_polls").WhereEq("web_source_id", sourceID).OrderByDesc("id").Limit(historyPolls).Get[models.WebSourcePoll](ctx)
}

func storedItems(ctx context.Context, sourceID string) ([]models.WebSourceItem, error) {
	return db.Table("web_source_items").WhereEq("web_source_id", sourceID).Get[models.WebSourceItem](ctx)
}

func (s *Service) pollState(ctx context.Context, src models.WebSource, at time.Time) (PollState, error) {
	rows, err := recentPolls(ctx, src.ID)
	if err != nil {
		return PollState{}, err
	}
	state := PollState{ETag: deref(src.Etag), LastModified: deref(src.LastModified), LinkSetHash: deref(src.LinkSetHash)}
	for _, r := range rows {
		state.History = append(state.History, PollRecord{
			URLs: r.URLs.V, Titles: r.Titles.V,
			Fingerprint: Fingerprint{URLTemplate: r.URLTemplate, DateFrac: r.DateFrac, TitleShape: r.TitleShape},
		})
	}
	known, err := storedItems(ctx, src.ID)
	if err != nil {
		return PollState{}, err
	}
	for _, k := range known {
		it := Item{URL: k.URL, Title: k.Title}
		if k.PublishedAt != nil {
			it.Date = k.PublishedAt.UTC()
		}
		state.Known = append(state.Known, it)
	}

	modelLeft, err := s.modelBudgetLeft(ctx)
	if err != nil {
		return PollState{}, err
	}
	state.AllowModelRepair = modelLeft
	switch last, err := modelRepairs(src.ID).OrderByDesc("attempted_at").Value[time.Time](ctx, "attempted_at"); {
	case err == nil:
		state.AllowModelRepair = modelLeft && at.Sub(last) >= modelRepairGap
	case !db.IsNotFound(err):
		return PollState{}, err
	}

	state.WeeklyAlarm, err = weeklyAlarmOpen(ctx, src)
	if err != nil {
		return PollState{}, err
	}
	since, every := src.SetupAt, checkEvery
	if src.LastCheckedAt != nil {
		since = *src.LastCheckedAt
	}
	if state.WeeklyAlarm {
		every = checkRetry
	}
	state.CheckDue = modelLeft && at.Sub(since) >= every
	return state, nil
}

func weeklyAlarmOpen(ctx context.Context, src models.WebSource) (bool, error) {
	last, err := db.Table("web_source_repairs").
		WhereEq("web_source_id", src.ID).WhereEq("cause", string(RepairCauseWeeklyCheck)).
		OrderByDesc("id").First[models.WebSourceRepair](ctx)
	if db.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return RepairOutcome(last.Outcome) == RepairUnresolved && src.LastCheckedAt != nil &&
		!last.AttemptedAt.Before(*src.LastCheckedAt) && !last.AttemptedAt.Before(src.SetupAt), nil
}

func unpublished(ctx context.Context, sourceID string, items []Item) (fresh, moved []Item, err error) {
	known, err := storedItems(ctx, sourceID)
	if err != nil {
		return nil, nil, err
	}
	urls := make(map[string]bool, len(known))
	byTitle := make(map[string][]string, len(known))
	var oldest time.Time
	for _, k := range known {
		urls[postkey.URL(k.URL)] = true
		byTitle[postkey.Title(k.Title)] = append(byTitle[postkey.Title(k.Title)], k.URL)
		if k.PublishedAt != nil && (oldest.IsZero() || k.PublishedAt.Before(oldest)) {
			oldest = k.PublishedAt.UTC()
		}
	}
	current := make(map[string]bool, len(items))
	for _, it := range items {
		current[postkey.URL(it.URL)] = true
	}
	for _, it := range items {
		switch {
		case urls[postkey.URL(it.URL)] || (!it.Date.IsZero() && !oldest.IsZero() && it.Date.Before(oldest)):
		case movedFrom(it.URL, byTitle[postkey.Title(it.Title)], current):
			moved = append(moved, it)
		default:
			fresh = append(fresh, it)
		}
	}
	return fresh, moved, nil
}

func movedFrom(newURL string, sameTitle []string, current map[string]bool) bool {
	shape := webfeed.URLTemplate(newURL)
	for _, old := range sameTitle {
		if !current[postkey.URL(old)] && webfeed.URLTemplate(old) != shape {
			return true
		}
	}
	return false
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func orKeep(v string, old *string) *string {
	if v == "" {
		return old
	}
	return &v
}
