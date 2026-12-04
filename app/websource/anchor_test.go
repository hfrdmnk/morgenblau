package websource

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"go.laravel.com/db"

	"app/database/factories"
	"app/models"
)

const otherReader = "did:plc:otherreader"

func unsureSource(t *testing.T, env *testEnv, followers ...string) Preview {
	t.Helper()
	env.gen.generated.Health = HealthNeedsAttention
	env.gen.generated.HealthReason = unsureReason
	first, err := env.service.Create(env.ctx, env.uid(testDID), "https://news.example.com/", "")
	if err != nil {
		t.Fatal(err)
	}
	addFeed(t, env, first.Source.FeedURL)
	if len(followers) > 0 {
		subscribe(t, env, first.Source.FeedURL, followers...)
	}
	env.advance(time.Hour)
	return first
}

type confirmer struct {
	calls int
	ctx   context.Context
	reply Confirmation
	err   error
}

func (c *confirmer) confirm(ctx context.Context) (Confirmation, error) {
	c.calls++
	c.ctx = ctx
	return c.reply, c.err
}

func anchoredGenerated(onPage bool, c *confirmer) Generated {
	gen := Generated{
		Recipe: json.RawMessage(`{"version":1,"mode":"css"}`), Title: "Example Publication", SiteURL: "https://news.example.com/", Health: HealthOK,
		Items:        []Item{{URL: "https://news.example.com/related/a", Title: "Related A"}, {URL: "https://news.example.com/related/b", Title: "Related B"}},
		Fingerprint:  Fingerprint{URLTemplate: "news.example.com/related/*"},
		AnchorOnPage: onPage,
	}
	if c != nil {
		gen.Confirm = c.confirm
	}
	return gen
}

func sourceState(t *testing.T, env *testEnv, id string) string {
	t.Helper()
	row, err := findSource(env.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	row.OfferedAt = nil
	items, err := db.Table("web_source_items").WhereEq("web_source_id", id).OrderBy("url").Get[models.WebSourceItem](env.ctx)
	if err != nil {
		t.Fatal(err)
	}
	polls, err := db.Table("web_source_polls").WhereEq("web_source_id", id).OrderBy("id").Get[models.WebSourcePoll](env.ctx)
	if err != nil {
		t.Fatal(err)
	}
	repairs, err := db.Table("web_source_repairs").WhereEq("web_source_id", id).OrderBy("id").Get[models.WebSourceRepair](env.ctx)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%+v\n%s\n%+v\n%+v\n%+v", row, row.Recipe.V, items, polls, repairs)
}

func spendRows(t *testing.T, env *testEnv) []string {
	t.Helper()
	rows, err := db.Table("web_model_spend").OrderBy("id").Get[models.WebModelSpend](env.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range rows {
		out = append(out, fmt.Sprintf("%s %v", r.Kind, r.USD))
	}
	return out
}

func anchoredBy(t *testing.T, env *testEnv, id string) (userID *int64, at *time.Time) {
	t.Helper()
	row, err := findSource(env.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return row.AnchoredByUserID, row.AnchoredAt
}

func TestAnAnchorOfASharedSourceThatFailsLeavesItAsItWas(t *testing.T) {
	for name, tc := range map[string]struct {
		onPage    bool
		confirm   *confirmer
		overspent bool
		want      AnchorRejection
		calls     int
		spend     []string
	}{
		"post not linked on the page": {onPage: false, confirm: &confirmer{reply: Confirmation{Agreed: true}}, want: AnchorNotOnPage},
		"the model doubts the list": {onPage: true, confirm: &confirmer{reply: Confirmation{Reason: "a related list", USD: 0.0002}},
			want: AnchorNotConfirmed, calls: 1, spend: []string{"anchor_check 0.0002"}},
		"the model call fails": {onPage: true, confirm: &confirmer{reply: Confirmation{USD: 0.0001}, err: errors.New("overloaded")},
			want: AnchorNotConfirmed, calls: 1, spend: []string{"anchor_check 0.0001"}},
		"no model is configured":    {onPage: true, want: AnchorNotConfirmed},
		"the model budget is spent": {onPage: true, confirm: &confirmer{reply: Confirmation{Agreed: true}}, overspent: true, want: AnchorNotConfirmed},
	} {
		t.Run(name, func(t *testing.T) {
			env := newTestEnv(t)
			first := unsureSource(t, env, otherReader, testDID)
			if tc.overspent {
				env.client.Create(factories.WebModelSpend, func(s *models.WebModelSpend) { s.SpentAt, s.USD = env.now(), 1 })
			}
			before := sourceState(t, env, first.Source.ID)
			spentBefore := spendRows(t, env)

			env.gen.generated = anchoredGenerated(tc.onPage, tc.confirm)
			got, err := env.service.Create(env.ctx, env.uid(testDID), "https://news.example.com/", "https://news.example.com/related/a")
			if err != nil {
				t.Fatal(err)
			}
			if env.gen.setupCount() != 2 {
				t.Fatalf("setups = %d, want the anchored setup run", env.gen.setupCount())
			}
			if got.AnchorRejected != tc.want {
				t.Errorf("anchor rejected = %q, want %q", got.AnchorRejected, tc.want)
			}
			if got.Source != first.Source || got.ItemCount != first.ItemCount || len(got.Items) != len(first.Items) {
				t.Errorf("preview = %+v, want the unchanged %+v", got, first)
			}
			if after := sourceState(t, env, first.Source.ID); after != before {
				t.Errorf("source changed beyond offered_at, which offering it to the anchoring reader stamps for the sweep:\nbefore %s\nafter  %s", before, after)
			}
			if tc.confirm != nil && tc.confirm.calls != tc.calls {
				t.Errorf("model checks = %d, want %d", tc.confirm.calls, tc.calls)
			}
			if spent := spendRows(t, env); fmt.Sprint(spent) != fmt.Sprint(append(spentBefore, tc.spend...)) {
				t.Errorf("spend = %v, want %v then %v", spent, spentBefore, tc.spend)
			}
		})
	}
}

func TestAnAnchorCannotReplaceASourceAnotherReaderFollowsAtItsLegacyURL(t *testing.T) {
	env := newTestEnv(t)
	first := unsureSource(t, env)
	legacy := testBase + "/web/" + first.Source.ID
	subscribe(t, env, legacy, otherReader)
	env.gen.generated = anchoredGenerated(false, &confirmer{reply: Confirmation{Agreed: true}})
	got, err := env.service.Create(env.ctx, env.uid(testDID), "https://news.example.com/", "https://news.example.com/related/a")
	if err != nil {
		t.Fatal(err)
	}
	if got.AnchorRejected != AnchorNotOnPage || got.Source != first.Source {
		t.Errorf("preview = %+v, want the shared source kept with %q", got, AnchorNotOnPage)
	}
}

func TestAConfirmedAnchorReplacesASharedSourceAndRecordsWhoPointed(t *testing.T) {
	env := newTestEnv(t)
	first := unsureSource(t, env, otherReader)
	c := &confirmer{reply: Confirmation{Agreed: true, USD: 0.0002}}
	env.gen.generated = anchoredGenerated(true, c)
	got, err := env.service.Create(env.ctx, env.uid(testDID), "https://news.example.com/", "https://news.example.com/related/a")
	if err != nil {
		t.Fatal(err)
	}
	if c.calls != 1 {
		t.Fatalf("model checks = %d, want 1", c.calls)
	}
	setupDeadline, _ := env.gen.setupCtxs[1].Deadline()
	if deadline, ok := c.ctx.Deadline(); !ok || !deadline.Equal(setupDeadline) {
		t.Errorf("check deadline = %v (%v), want the setup's %v so the answer reaches the reader in time", deadline, ok, setupDeadline)
	}
	if got.AnchorRejected != "" || got.Source.ID != first.Source.ID || got.Source.Health != HealthOK || got.Source.NeedsAnchor {
		t.Errorf("preview = %+v, want the anchored setup in force", got)
	}
	if row := readSource(t, env, first.Source.ID); row.recipe != canon(`{"version":1,"mode":"css"}`) {
		t.Errorf("recipe = %s, want the anchored one", row.recipe)
	}
	if spent := spendRows(t, env); fmt.Sprint(spent) != "[anchor_check 0.0002]" {
		t.Errorf("spend = %v", spent)
	}
	by, at := anchoredBy(t, env, first.Source.ID)
	if by == nil || *by != env.uid(testDID) || at == nil || !at.Equal(env.now()) {
		t.Errorf("anchored by %v at %v, want %d at %s", by, at, env.uid(testDID), env.now())
	}
}

func TestAnAnchorOfASourceNoOneElseFollowsAppliesWithoutAModelCheck(t *testing.T) {
	for name, followers := range map[string][]string{
		"nobody follows it":          nil,
		"only the reader follows it": {testDID},
	} {
		t.Run(name, func(t *testing.T) {
			env := newTestEnv(t)
			first := unsureSource(t, env, followers...)
			c := &confirmer{}
			env.gen.generated = anchoredGenerated(false, c)
			got, err := env.service.Create(env.ctx, env.uid(testDID), "https://news.example.com/", "https://news.example.com/related/a")
			if err != nil {
				t.Fatal(err)
			}
			if c.calls != 0 || got.AnchorRejected != "" || got.Source.Health != HealthOK {
				t.Errorf("model checks = %d, preview = %+v; want the anchored setup applied as before", c.calls, got)
			}
			if did, at := anchoredBy(t, env, first.Source.ID); did == nil || *did != env.uid(testDID) || at == nil {
				t.Errorf("anchored by %v at %v, want %s recorded", did, at, testDID)
			}
		})
	}
}

func TestAnAnchorThatWouldNotReplaceTheSourceSaysSoAndSpendsNoModelCall(t *testing.T) {
	for name, followers := range map[string][]string{
		"followed by others": {otherReader},
		"followed by no one": nil,
	} {
		t.Run(name, func(t *testing.T) {
			env := newTestEnv(t)
			first := unsureSource(t, env, followers...)
			c := &confirmer{reply: Confirmation{Agreed: true}}
			env.gen.generated = anchoredGenerated(true, c)
			env.gen.generated.Health = HealthNeedsAttention
			got, err := env.service.Create(env.ctx, env.uid(testDID), "https://news.example.com/", "https://news.example.com/related/a")
			if err != nil {
				t.Fatal(err)
			}
			if c.calls != 0 || got.AnchorRejected != AnchorNoBetter || got.Source != first.Source || got.ItemCount != first.ItemCount {
				t.Errorf("model checks = %d, preview = %+v; want the old setup kept and the reader told", c.calls, got)
			}
			if did, _ := anchoredBy(t, env, first.Source.ID); did != nil {
				t.Errorf("a kept setup recorded %d as its anchor", *did)
			}
		})
	}
}

func TestAnUnanchoredSetupThatKeepsTheOldOneRejectsNoAnchor(t *testing.T) {
	env := newTestEnv(t)
	first := unsureSource(t, env, otherReader)
	env.gen.generated.Recipe = json.RawMessage(`{"version":1,"mode":"css"}`)
	got, err := env.service.Create(env.ctx, env.uid(testDID), "https://news.example.com/", "")
	if err != nil {
		t.Fatal(err)
	}
	if env.gen.setupCount() != 2 || got.AnchorRejected != "" || got.Source != first.Source {
		t.Errorf("setups = %d, preview = %+v; want a stale rerun kept without an anchor verdict", env.gen.setupCount(), got)
	}
}

func TestANewSourceRecordsWhoAnchoredIt(t *testing.T) {
	env := newTestEnv(t)
	got, err := env.service.Create(env.ctx, env.uid(testDID), "https://news.example.com/", "https://news.example.com/posts/third")
	if err != nil {
		t.Fatal(err)
	}
	if did, at := anchoredBy(t, env, got.Source.ID); did == nil || *did != env.uid(testDID) || at == nil || !at.Equal(env.now()) {
		t.Errorf("anchored by %v at %v", did, at)
	}
	plain, err := env.service.Create(env.ctx, env.uid(testDID), "https://other.example.com/", "")
	if err != nil {
		t.Fatal(err)
	}
	if did, at := anchoredBy(t, env, plain.Source.ID); did != nil || at != nil {
		t.Errorf("an unanchored setup recorded %v at %v", did, at)
	}
}
