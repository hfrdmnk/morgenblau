package api

import (
	"context"
	"log/slog"
	"math"
	"net/http"
	"sort"
	"time"

	"morgenblau/internal/database/db"
	"morgenblau/internal/newsletter"
)

const (
	catchupDays            = 7
	catchupLimit           = 10
	catchupFrequencyWindow = 90 * 24 * time.Hour
	catchupMaxGap          = 365 * 24 * time.Hour
	catchupPrimaryBoost    = 1.5
	catchupOpenedDamping   = 0.25
)

type CatchupReader interface {
	ListCatchupCandidatesForUser(ctx context.Context, arg db.ListCatchupCandidatesForUserParams) ([]db.ListCatchupCandidatesForUserRow, error)
}

type newsletterCatchupReader interface {
	ListCatchupMessages(ctx context.Context, did string, start, end, frequencyStart time.Time) ([]newsletter.CatchupMessage, error)
}

type CatchupResponse struct {
	Entries []EntryWire `json:"entries"`
}

type catchupCandidate struct {
	source    string
	published time.Time
	previous  time.Time
	recent    int64
	primary   bool
	opened    bool
	entry     EntryWire
}

func CatchupHandler(reader CatchupReader, privateReaders ...newsletterCatchupReader) http.Handler {
	return catchupHandler(time.Now, reader, privateReaders...)
}

func catchupHandler(now func() time.Time, reader CatchupReader, privateReaders ...newsletterCatchupReader) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess, ok := requireSession(w, r)
		if !ok {
			return
		}
		since, until, err := catchupBounds(r.URL.Query().Get("timezone"), now())
		if err != nil {
			writeError(w, http.StatusBadRequest, codeInvalidRequest, err.Error())
			return
		}
		did := sess.Data.AccountDID.String()
		frequencySince := until.Add(-catchupFrequencyWindow)
		rows, err := reader.ListCatchupCandidatesForUser(r.Context(), db.ListCatchupCandidatesForUserParams{
			Did:            did,
			Since:          since.Format(time.RFC3339),
			Until:          until.Format(time.RFC3339),
			FrequencySince: frequencySince.Format(time.RFC3339),
		})
		if err != nil {
			slog.Warn("/api/catchup: list failed", "err", err)
			writeError(w, http.StatusInternalServerError, codeInternalError, "internal error")
			return
		}
		candidates := make([]catchupCandidate, 0, len(rows))
		for _, row := range rows {
			candidates = append(candidates, feedCatchupCandidate(row))
		}
		if len(privateReaders) > 0 && privateReaders[0] != nil {
			privateResponse(w)
			messages, err := privateReaders[0].ListCatchupMessages(r.Context(), did, since, until, frequencySince)
			if err != nil {
				writeNewsletterError(w, err)
				return
			}
			for _, message := range messages {
				candidates = append(candidates, newsletterCatchupCandidate(message))
			}
		}
		writeJSON(w, CatchupResponse{Entries: rankCatchup(candidates, catchupLimit)})
	})
}

func catchupBounds(timezone string, now time.Time) (time.Time, time.Time, error) {
	today, until, _, err := digestDayBounds("", timezone, now)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	first, _ := time.Parse("2006-01-02", today)
	_, since, _, err := digestDayBounds(first.AddDate(0, 0, -catchupDays).Format("2006-01-02"), timezone, now)
	return since, until, err
}

func feedCatchupCandidate(row db.ListCatchupCandidatesForUserRow) catchupCandidate {
	published, _ := time.Parse(time.RFC3339, row.PublishedAt)
	previous, _ := time.Parse(time.RFC3339, row.PreviousPublishedAt)
	wire := entryListRowToWire(entryListFields{
		ID:           row.ID,
		EntrySlug:    row.EntrySlug,
		Title:        row.Title,
		Url:          row.Url,
		ContentType:  row.ContentType,
		PublishedAt:  row.PublishedAt,
		FeedUrl:      row.FeedUrl,
		FeedTitle:    row.FeedTitle,
		CatalogTitle: row.CatalogTitle,
		FeedSiteUrl:  row.FeedSiteUrl,
		FeedIconUrl:  row.FeedIconUrl,
		ContentHtml:  row.ContentHtml,
		Metadata:     row.Metadata,
	})
	wire.Source.Rkey = row.SubscriptionRkey
	wire.Source.Primary = row.IsPrimary != 0
	wire.Image = entryImagePath(row.EntrySlug, row.Metadata, row.Url)
	return catchupCandidate{
		source:    "feed:" + row.FeedUrl,
		published: published,
		previous:  previous,
		recent:    row.RecentPostCount,
		primary:   row.IsPrimary != 0,
		opened:    row.Opened,
		entry:     wire,
	}
}

func newsletterCatchupCandidate(message newsletter.CatchupMessage) catchupCandidate {
	candidate := catchupCandidate{
		source:    "newsletter:" + message.SourceID,
		published: message.ReceivedAt,
		recent:    message.RecentCount,
		primary:   message.SourcePrimary,
		opened:    message.Opened,
		entry:     newsletterMessageToWire(message.Message),
	}
	if message.PreviousReceivedAt != nil {
		candidate.previous = *message.PreviousReceivedAt
	}
	return candidate
}

func rankCatchup(candidates []catchupCandidate, limit int) []EntryWire {
	type scored struct {
		candidate catchupCandidate
		score     float64
	}
	best := map[string]scored{}
	for _, candidate := range candidates {
		next := scored{candidate: candidate, score: catchupScore(candidate)}
		if kept, ok := best[candidate.source]; !ok || next.score > kept.score {
			best[candidate.source] = next
		}
	}
	ranked := make([]scored, 0, len(best))
	for _, candidate := range best {
		ranked = append(ranked, candidate)
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		return ranked[i].candidate.published.After(ranked[j].candidate.published)
	})
	entries := make([]EntryWire, 0, min(limit, len(ranked)))
	for _, candidate := range ranked[:min(limit, len(ranked))] {
		entries = append(entries, candidate.candidate.entry)
	}
	return entries
}

func catchupScore(candidate catchupCandidate) float64 {
	typical := catchupFrequencyWindow / time.Duration(max(candidate.recent, 1))
	gap := typical
	if !candidate.previous.IsZero() {
		gap = min(candidate.published.Sub(candidate.previous), catchupMaxGap)
	}
	score := math.Sqrt(gap.Hours() * typical.Hours())
	if candidate.primary {
		score *= catchupPrimaryBoost
	}
	if candidate.opened {
		score *= catchupOpenedDamping
	}
	return score
}

type FeedEntryOpener interface {
	MarkFeedEntryOpened(ctx context.Context, arg db.MarkFeedEntryOpenedParams) (int64, error)
}

func EntryOpenHandler(feeds FeedEntryOpener) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess, ok := requireSession(w, r)
		if !ok {
			return
		}
		affected, err := feeds.MarkFeedEntryOpened(r.Context(), db.MarkFeedEntryOpenedParams{
			Did:       sess.Data.AccountDID.String(),
			EntrySlug: r.PathValue("slug"),
			OpenedAt:  time.Now().UTC().Format(time.RFC3339),
		})
		if err != nil {
			slog.Warn("/api/entries/open: mark failed", "err", err)
			writeError(w, http.StatusInternalServerError, codeInternalError, "internal error")
			return
		}
		if affected == 0 {
			writeError(w, http.StatusNotFound, codeNotFound, "not found")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
