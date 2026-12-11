package catchups

import (
	"context"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/actions"
	"app/handlers/digests"
	"app/models"
	"app/newsletters"
)

type Catchup struct {
	Entries      []any `json:"entries"`
	HasActiveJob bool  `json:"hasActiveJob"`
}

func Index(r *web.Request) *web.Response {
	reader, zone := models.CurrentUser(r), r.Header.Get("X-Timezone")
	return inertia.Render("Digest/Catchup", inertia.Props{
		"catchup": inertia.Defer(func(ctx context.Context) (Catchup, error) {
			return Week(ctx, reader.ID, zone)
		}),
		"hasSources": inertia.Defer(func(ctx context.Context) (bool, error) {
			return digests.HasSources(ctx, reader.ID)
		}),
	}).WithHeader("Cache-Control", "private, no-store")
}

func Week(ctx context.Context, userID int64, zone string) (Catchup, error) {
	window := actions.CatchupWeek(zone, date.Now(ctx))
	run, err := actions.ActiveRun(ctx, userID)
	if err != nil {
		return Catchup{}, err
	}
	candidates, err := actions.CatchupCandidates(ctx, userID, window)
	if err != nil {
		return Catchup{}, err
	}
	issues, err := newsletters.CatchupEntries(ctx, userID, window.Since, window.Until, window.FrequencySince)
	if err != nil {
		return Catchup{}, err
	}
	for _, issue := range issues {
		candidate := actions.CatchupCandidate{
			Source:    "newsletter:" + issue.SourceID,
			Published: issue.PublishedAt,
			Recent:    issue.RecentCount,
			Primary:   issue.Primary,
			Opened:    issue.Opened,
			Entry:     issue.Entry,
		}
		if issue.PreviousReceivedAt != nil {
			candidate.Previous = *issue.PreviousReceivedAt
		}
		candidates = append(candidates, candidate)
	}
	return Catchup{Entries: actions.RankCatchup(candidates), HasActiveJob: run != nil}, nil
}
