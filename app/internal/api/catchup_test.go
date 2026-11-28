package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"morgenblau/internal/database/db"
	"morgenblau/internal/newsletter"
)

var catchupNow = time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)

const catchupDay = 24 * time.Hour

func candidate(slug, source string, published time.Time, previous time.Duration, recent int64) catchupCandidate {
	c := catchupCandidate{source: source, published: published, recent: recent, entry: EntryWire{EntrySlug: slug}}
	if previous > 0 {
		c.previous = published.Add(-previous)
	}
	return c
}

func primary(c catchupCandidate) catchupCandidate {
	c.primary = true
	return c
}

func opened(c catchupCandidate) catchupCandidate {
	c.opened = true
	return c
}

func slugs(entries []EntryWire) []string {
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry.EntrySlug)
	}
	return out
}

func TestRankCatchup_RarePostOutranksNewerPostsFromBusySources(t *testing.T) {
	got := slugs(rankCatchup([]catchupCandidate{
		candidate("daily-today", "daily", catchupNow.Add(-time.Hour), catchupDay, 80),
		candidate("rare-last-week", "rare", catchupNow.Add(-6*catchupDay), 60*catchupDay, 2),
	}, 10))
	if want := []string{"rare-last-week", "daily-today"}; !slices.Equal(got, want) {
		t.Errorf("rank = %v, want %v", got, want)
	}
}

func TestRankCatchup_BusySourceBackFromABreakStaysBelowARegularWeeklyPost(t *testing.T) {
	got := slugs(rankCatchup([]catchupCandidate{
		candidate("daily-after-break", "daily", catchupNow.Add(-catchupDay), 21*catchupDay, 70),
		candidate("weekly-regular", "weekly", catchupNow.Add(-2*catchupDay), 7*catchupDay, 13),
	}, 10))
	if want := []string{"weekly-regular", "daily-after-break"}; !slices.Equal(got, want) {
		t.Errorf("rank = %v, want %v", got, want)
	}
}

func TestRankCatchup_FirstStoredPostOfABusySourceIsNotTreatedAsRare(t *testing.T) {
	got := slugs(rankCatchup([]catchupCandidate{
		candidate("busy-oldest-stored", "busy", catchupNow.Add(-5*catchupDay), 0, 50),
		candidate("quiet-regular", "quiet", catchupNow.Add(-catchupDay), 20*catchupDay, 4),
	}, 10))
	if want := []string{"quiet-regular", "busy-oldest-stored"}; !slices.Equal(got, want) {
		t.Errorf("rank = %v, want %v", got, want)
	}
}

func TestRankCatchup_OnlyFirstPostOfANewSourceRanksAsRare(t *testing.T) {
	got := slugs(rankCatchup([]catchupCandidate{
		candidate("monthly-regular", "monthly", catchupNow.Add(-catchupDay), 30*catchupDay, 3),
		candidate("brand-new-blog", "new", catchupNow.Add(-3*catchupDay), 0, 1),
	}, 10))
	if want := []string{"brand-new-blog", "monthly-regular"}; !slices.Equal(got, want) {
		t.Errorf("rank = %v, want %v", got, want)
	}
}

func TestRankCatchup_PrimarySourceOutranksASlightlyRarerOne(t *testing.T) {
	got := slugs(rankCatchup([]catchupCandidate{
		candidate("ten-day", "other", catchupNow.Add(-catchupDay), 10*catchupDay, 9),
		primary(candidate("primary-weekly", "primary", catchupNow.Add(-2*catchupDay), 7*catchupDay, 13)),
	}, 10))
	if want := []string{"primary-weekly", "ten-day"}; !slices.Equal(got, want) {
		t.Errorf("rank = %v, want %v", got, want)
	}
}

func TestRankCatchup_OpenedPostSinksBelowOneNearlyAsRareButStaysAboveCommonOnes(t *testing.T) {
	got := slugs(rankCatchup([]catchupCandidate{
		candidate("weekly", "weekly", catchupNow.Add(-catchupDay), 7*catchupDay, 13),
		opened(candidate("monthly-opened", "monthly", catchupNow.Add(-2*catchupDay), 30*catchupDay, 3)),
		candidate("biweekly", "biweekly", catchupNow.Add(-3*catchupDay), 20*catchupDay, 5),
	}, 10))
	if want := []string{"biweekly", "monthly-opened", "weekly"}; !slices.Equal(got, want) {
		t.Errorf("rank = %v, want %v", got, want)
	}
}

func TestRankCatchup_KeepsOnlyTheRarestPostOfEachSource(t *testing.T) {
	got := slugs(rankCatchup([]catchupCandidate{
		candidate("rare-follow-up", "rare", catchupNow.Add(-catchupDay), 2*catchupDay, 3),
		candidate("weekly", "weekly", catchupNow.Add(-2*catchupDay), 7*catchupDay, 13),
		candidate("rare-return", "rare", catchupNow.Add(-3*catchupDay), 120*catchupDay, 3),
	}, 10))
	if want := []string{"rare-return", "weekly"}; !slices.Equal(got, want) {
		t.Errorf("rank = %v, want %v", got, want)
	}
}

func TestRankCatchup_StopsAtTheLimit(t *testing.T) {
	var candidates []catchupCandidate
	for i := range 12 {
		candidates = append(candidates, candidate(fmt.Sprintf("post-%02d", i), fmt.Sprintf("s%02d", i), catchupNow.Add(-catchupDay), time.Duration(i+1)*catchupDay, 3))
	}

	got := slugs(rankCatchup(candidates, 10))
	if len(got) != 10 || got[0] != "post-11" || slices.Contains(got, "post-00") || slices.Contains(got, "post-01") {
		t.Errorf("rank = %v, want the ten longest gaps, longest first", got)
	}
}

type fakeCatchupReader struct {
	got  db.ListCatchupCandidatesForUserParams
	rows []db.ListCatchupCandidatesForUserRow
}

func (f *fakeCatchupReader) ListCatchupCandidatesForUser(_ context.Context, arg db.ListCatchupCandidatesForUserParams) ([]db.ListCatchupCandidatesForUserRow, error) {
	f.got = arg
	return f.rows, nil
}

type fakeCatchupNewsletters struct {
	did                        string
	start, end, frequencyStart time.Time
	messages                   []newsletter.CatchupMessage
}

func (f *fakeCatchupNewsletters) ListCatchupMessages(_ context.Context, did string, start, end, frequencyStart time.Time) ([]newsletter.CatchupMessage, error) {
	f.did, f.start, f.end, f.frequencyStart = did, start, end, frequencyStart
	return f.messages, nil
}

func feedRow(slug, feed string, published time.Time, previous time.Duration, recent int64) db.ListCatchupCandidatesForUserRow {
	row := db.ListCatchupCandidatesForUserRow{EntrySlug: slug, FeedUrl: feed, PublishedAt: published.Format(time.RFC3339), RecentPostCount: recent}
	if previous > 0 {
		row.PreviousPublishedAt = published.Add(-previous).Format(time.RFC3339)
	}
	return row
}

func TestCatchup_CoversTheSevenLocalDaysBeforeToday(t *testing.T) {
	reader := &fakeCatchupReader{}
	letters := &fakeCatchupNewsletters{}
	now := time.Date(2026, 11, 28, 0, 30, 0, 0, time.UTC)
	h := catchupHandler(func() time.Time { return now }, reader, letters)
	req := withSession(httptest.NewRequest(http.MethodGet, "/api/catchup?timezone=America%2FLos_Angeles", nil), "did:plc:alice", "sid-1")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rr.Code, rr.Body)
	}
	want := db.ListCatchupCandidatesForUserParams{
		Did:            "did:plc:alice",
		Since:          "2026-11-20T08:00:00Z",
		Until:          "2026-11-27T08:00:00Z",
		FrequencySince: "2026-08-29T08:00:00Z",
	}
	if reader.got != want {
		t.Errorf("params = %+v, want %+v", reader.got, want)
	}
	if letters.did != "did:plc:alice" || letters.start.Format(time.RFC3339) != want.Since || letters.end.Format(time.RFC3339) != want.Until || letters.frequencyStart.Format(time.RFC3339) != want.FrequencySince {
		t.Errorf("newsletter bounds = %s %v %v %v, want the feed bounds", letters.did, letters.start, letters.end, letters.frequencyStart)
	}
	if got := rr.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Errorf("Cache-Control = %q, want private, no-store with newsletters in the response", got)
	}
}

func TestCatchup_RanksNewslettersAmongFeedEntries(t *testing.T) {
	title := "A rare post"
	rare := feedRow("rare-post", "https://rare.example.com/feed", catchupNow.Add(-2*catchupDay), 45*catchupDay, 2)
	rare.Title = &title
	rare.SubscriptionRkey = "3kexample2a"
	rare.IsPrimary = 1
	reader := &fakeCatchupReader{rows: []db.ListCatchupCandidatesForUserRow{
		feedRow("busy", "https://busy.example.com/feed", catchupNow.Add(-time.Hour), time.Hour, 200),
		rare,
	}}
	previousIssue := catchupNow.Add(-200 * catchupDay)
	letters := &fakeCatchupNewsletters{messages: []newsletter.CatchupMessage{{
		Message:            newsletter.Message{ID: "m1", EntrySlug: "rare-letter", SourceID: "letter", SourceTitle: "Example Letter", Title: "A rare letter", ReceivedAt: catchupNow.Add(-3 * catchupDay)},
		PreviousReceivedAt: &previousIssue,
		RecentCount:        1,
	}}}
	h := catchupHandler(func() time.Time { return catchupNow }, reader, letters)
	req := withSession(httptest.NewRequest(http.MethodGet, "/api/catchup?timezone=UTC", nil), "did:plc:alice", "sid-1")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	var body CatchupResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v (%s)", err, rr.Body)
	}
	if got, want := slugs(body.Entries), []string{"rare-letter", "rare-post", "busy"}; !slices.Equal(got, want) {
		t.Fatalf("entries = %v, want %v", got, want)
	}
	letter, post := body.Entries[0], body.Entries[1]
	if letter.Source.Kind != "newsletter" || letter.Source.ID != "letter" {
		t.Errorf("letter source = %+v, want the newsletter source", letter.Source)
	}
	if post.Title == nil || *post.Title != title || post.Source.Rkey != "3kexample2a" || !post.Source.Primary {
		t.Errorf("post = %+v, want its title, rkey and primary flag", post)
	}
}

func TestCatchup_RejectsAnUnknownTimezone(t *testing.T) {
	h := catchupHandler(func() time.Time { return catchupNow }, &fakeCatchupReader{})
	req := withSession(httptest.NewRequest(http.MethodGet, "/api/catchup?timezone=Mars%2FOlympus", nil), "did:plc:alice", "sid-1")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rr.Code)
	}
}

type fakeFeedOpens struct {
	known map[string]bool
	got   []db.MarkFeedEntryOpenedParams
}

func (f *fakeFeedOpens) MarkFeedEntryOpened(_ context.Context, arg db.MarkFeedEntryOpenedParams) (int64, error) {
	f.got = append(f.got, arg)
	if f.known[arg.EntrySlug] {
		return 1, nil
	}
	return 0, nil
}

func TestEntryOpen_RecordsTheReadersFeedEntryAndHidesOthers(t *testing.T) {
	feeds := &fakeFeedOpens{known: map[string]bool{"post": true}}
	h := EntryOpenHandler(feeds)
	for slug, want := range map[string]int{"post": http.StatusNoContent, "elsewhere": http.StatusNotFound} {
		req := withSession(httptest.NewRequest(http.MethodPost, "/api/entries/"+slug+"/open", nil), "did:plc:alice", "sid-1")
		req.SetPathValue("slug", slug)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Errorf("open %s status = %d, want %d", slug, rr.Code, want)
		}
	}
	if len(feeds.got) != 2 || feeds.got[0].Did != "did:plc:alice" {
		t.Errorf("feed opens = %+v, want both slugs tried for alice", feeds.got)
	}
}
