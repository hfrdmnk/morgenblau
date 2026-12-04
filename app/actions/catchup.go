package actions

import (
	"context"
	"math"
	"slices"
	"time"

	"go.laravel.com/db"
)

const (
	catchupDays            = 7
	catchupLimit           = 10
	catchupFrequencyWindow = 90 * 24 * time.Hour
	catchupMaxGap          = 365 * 24 * time.Hour
	catchupPrimaryBoost    = 1.5
	catchupOpenedDamping   = 0.25
)

type CatchupWindow struct {
	Since, Until, FrequencySince time.Time
}

type CatchupCandidate struct {
	Source    string
	Published time.Time
	Previous  time.Time
	Recent    int64
	Primary   bool
	Opened    bool
	Entry     any
}

func CatchupWeek(zone string, now time.Time) CatchupWindow {
	today, until, _ := DigestDay("", zone, now)
	first, _ := time.Parse(dateLayout, today)
	_, since, _ := DigestDay(first.AddDate(0, 0, -catchupDays).Format(dateLayout), zone, now)
	return CatchupWindow{Since: since, Until: until, FrequencySince: until.Add(-catchupFrequencyWindow)}
}

func CatchupCandidates(ctx context.Context, userID int64, window CatchupWindow) ([]CatchupCandidate, error) {
	type candidateRow struct {
		postRow
		PreviousPublishedAt *time.Time
		RecentCount         int64
		Opened              bool
	}
	posts := followedPosts(userID).WhereGe("e.published_at", window.Since.UTC()).WhereLt("e.published_at", window.Until.UTC())
	previous := db.Table("feed_entries as b").
		SelectRaw("max(b.published_at)").
		WhereColumn("b.feed_id", "=", "p.feed_id").
		WhereColumn("b.published_at", "<", "p.published_at")
	recent := db.Table("feed_entries as c").
		SelectRaw("count(*)").
		WhereColumn("c.feed_id", "=", "p.feed_id").
		WhereGe("c.published_at", window.FrequencySince.UTC()).
		WhereLt("c.published_at", window.Until.UTC())
	opened := db.Table("entry_opens as o").
		SelectRaw("count(*) > 0").
		WhereEq("o.user_id", userID).
		WhereColumn("o.feed_entry_id", "=", "p.id").
		WhereLt("o.opened_at", window.Until.UTC())
	rows, err := db.TableSub(posts, "p").
		Select("p.*").
		SelectSub(previous, "previous_published_at").
		SelectSub(recent, "recent_count").
		SelectSub(opened, "opened").
		OrderByDesc("p.published_at").
		OrderByDesc("p.id").
		Get[candidateRow](ctx)
	if err != nil {
		return nil, err
	}
	out := make([]CatchupCandidate, 0, len(rows))
	for _, row := range rows {
		candidate := CatchupCandidate{
			Source:  "feed:" + row.FeedURL,
			Recent:  row.RecentCount,
			Primary: row.IsPrimary,
			Opened:  row.Opened,
			Entry:   row.listed(),
		}
		if row.PublishedAt != nil {
			candidate.Published = *row.PublishedAt
		}
		if row.PreviousPublishedAt != nil {
			candidate.Previous = *row.PreviousPublishedAt
		}
		out = append(out, candidate)
	}
	return out, nil
}

func RankCatchup(candidates []CatchupCandidate) []any {
	type scored struct {
		candidate CatchupCandidate
		score     float64
	}
	best := map[string]scored{}
	for _, candidate := range candidates {
		next := scored{candidate: candidate, score: catchupScore(candidate)}
		if kept, ok := best[candidate.Source]; !ok || next.score > kept.score {
			best[candidate.Source] = next
		}
	}
	ranked := make([]scored, 0, len(best))
	for _, candidate := range best {
		ranked = append(ranked, candidate)
	}
	slices.SortFunc(ranked, func(a, b scored) int {
		if a.score != b.score {
			if a.score > b.score {
				return -1
			}
			return 1
		}
		return b.candidate.Published.Compare(a.candidate.Published)
	})
	entries := make([]any, 0, min(catchupLimit, len(ranked)))
	for _, candidate := range ranked[:min(catchupLimit, len(ranked))] {
		entries = append(entries, candidate.candidate.Entry)
	}
	return entries
}

func catchupScore(candidate CatchupCandidate) float64 {
	typical := catchupFrequencyWindow / time.Duration(max(candidate.Recent, 1))
	gap := typical
	if !candidate.Previous.IsZero() {
		gap = min(candidate.Published.Sub(candidate.Previous), catchupMaxGap)
	}
	score := math.Sqrt(gap.Hours() * typical.Hours())
	if candidate.Primary {
		score *= catchupPrimaryBoost
	}
	if candidate.Opened {
		score *= catchupOpenedDamping
	}
	return score
}
