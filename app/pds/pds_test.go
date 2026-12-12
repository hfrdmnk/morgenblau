package pds_test

import (
	"context"
	"errors"
	"testing"

	"github.com/bluesky-social/indigo/atproto/syntax"

	"go.laravel.com/eventtest"

	"app/atprepo"
	"app/atsession"
	"app/database/factories"
	"app/events"
	"app/models"
	"app/pds"
	"app/tests"
)

const collection = syntax.NSID("blue.morgen.feed.save")

type countingRepo struct {
	commits int
}

func (c *countingRepo) CreateRecord(context.Context, *atsession.Session, syntax.NSID, map[string]any) (*atprepo.RecordRef, error) {
	c.commits++
	return &atprepo.RecordRef{URI: "at://did:plc:reader/blue.morgen.feed.save/3la"}, nil
}

func (c *countingRepo) PutRecord(context.Context, *atsession.Session, syntax.NSID, string, map[string]any) (*atprepo.RecordRef, error) {
	c.commits++
	return &atprepo.RecordRef{}, nil
}

func (c *countingRepo) PutRecordIfCID(context.Context, *atsession.Session, syntax.NSID, string, map[string]any, string) (*atprepo.RecordRef, error) {
	c.commits++
	return &atprepo.RecordRef{}, nil
}

func (c *countingRepo) CreateRecordIfCommit(context.Context, *atsession.Session, syntax.NSID, map[string]any, string) (*atprepo.RecordRef, error) {
	c.commits++
	return &atprepo.RecordRef{}, nil
}

func (c *countingRepo) GetLatestCommit(context.Context, *atsession.Session, syntax.NSID) (string, error) {
	return "bafyhead", nil
}

func (c *countingRepo) DeleteRecord(context.Context, *atsession.Session, syntax.NSID, string) error {
	c.commits++
	return nil
}

func (c *countingRepo) ApplyWrites(context.Context, *atsession.Session, []atprepo.RecordWrite) ([]*atprepo.RecordRef, error) {
	c.commits++
	return nil, nil
}

func (c *countingRepo) ListRecords(context.Context, *atsession.Session, syntax.NSID) ([]atprepo.ListedRecord, error) {
	return nil, nil
}

func (c *countingRepo) GetRecord(context.Context, *atsession.Session, syntax.NSID, syntax.RecordKey) (*atprepo.ListedRecord, error) {
	return nil, nil
}

func commitKinds() map[string]func(context.Context, pds.Gate) error {
	return map[string]func(context.Context, pds.Gate) error{
		"create": func(ctx context.Context, g pds.Gate) error {
			_, err := g.CreateRecord(ctx, nil, collection, map[string]any{})
			return err
		},
		"put": func(ctx context.Context, g pds.Gate) error {
			_, err := g.PutRecord(ctx, nil, collection, "3la", map[string]any{})
			return err
		},
		"createIfCommit": func(ctx context.Context, g pds.Gate) error {
			_, err := g.CreateRecordIfCommit(ctx, nil, collection, map[string]any{}, "bafyhead")
			return err
		},
		"putIfCID": func(ctx context.Context, g pds.Gate) error {
			_, err := g.PutRecordIfCID(ctx, nil, collection, "3la", map[string]any{}, "bafy")
			return err
		},
		"delete": func(ctx context.Context, g pds.Gate) error {
			return g.DeleteRecord(ctx, nil, collection, "3la")
		},
		"applyWrites": func(ctx context.Context, g pds.Gate) error {
			_, err := g.ApplyWrites(ctx, nil, []atprepo.RecordWrite{{Collection: collection, Rkey: "3la", Delete: true}})
			return err
		},
	}
}

func TestGateAllowsExactlyOneCommitOfAnyKindPerBudget(t *testing.T) {
	for first, spend := range commitKinds() {
		for second, again := range commitKinds() {
			t.Run(first+" then "+second, func(t *testing.T) {
				repo := &countingRepo{}
				gate := pds.Gate{Repo: repo}
				ctx := pds.WithBudget(context.Background())
				if err := spend(ctx, gate); err != nil {
					t.Fatalf("first commit: %v", err)
				}
				if err := again(ctx, gate); !errors.Is(err, pds.ErrCommitAlreadySpent) {
					t.Fatalf("second commit err = %v, want pds.ErrCommitAlreadySpent", err)
				}
				if repo.commits != 1 {
					t.Fatalf("PDS saw %d commits; the refused one must never reach it", repo.commits)
				}
			})
		}
	}
}

func TestGateRefusesEveryCommitOutsideABudgetedRequest(t *testing.T) {
	for kind, spend := range commitKinds() {
		repo := &countingRepo{}
		if err := spend(context.Background(), pds.Gate{Repo: repo}); !errors.Is(err, pds.ErrCommitAlreadySpent) {
			t.Errorf("%s outside a budget: err = %v, want pds.ErrCommitAlreadySpent", kind, err)
		}
		if repo.commits != 0 {
			t.Errorf("%s outside a budget reached the PDS", kind)
		}
	}
}

func TestEachBudgetIsIndependent(t *testing.T) {
	repo := &countingRepo{}
	gate := pds.Gate{Repo: repo}
	for range 2 {
		if _, err := gate.CreateRecord(pds.WithBudget(context.Background()), nil, collection, map[string]any{}); err != nil {
			t.Fatal(err)
		}
	}
	if repo.commits != 2 {
		t.Fatalf("commits = %d, want one per budget", repo.commits)
	}
}

func TestBulkBudgetAllowsTheGivenNumberOfCommits(t *testing.T) {
	repo := &countingRepo{}
	gate := pds.Gate{Repo: repo}
	ctx := pds.WithBudgetOf(context.Background(), 3)
	for i := range 3 {
		if err := gate.DeleteRecord(ctx, nil, collection, "3la"); err != nil {
			t.Fatalf("commit %d: %v", i+1, err)
		}
	}
	if err := gate.DeleteRecord(ctx, nil, collection, "3la"); !errors.Is(err, pds.ErrCommitAlreadySpent) {
		t.Fatalf("fourth commit err = %v, want pds.ErrCommitAlreadySpent", err)
	}
}

func TestReadsNeverSpendTheBudget(t *testing.T) {
	repo := &countingRepo{}
	gate := pds.Gate{Repo: repo}
	ctx := pds.WithBudget(context.Background())
	if _, err := gate.ListRecords(ctx, nil, collection); err != nil {
		t.Fatal(err)
	}
	if _, err := gate.GetRecord(ctx, nil, collection, "3la"); err != nil {
		t.Fatal(err)
	}
	if _, err := gate.GetLatestCommit(ctx, nil, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := gate.CreateRecord(ctx, nil, collection, map[string]any{}); err != nil {
		t.Fatalf("commit after reads: %v", err)
	}
}

func TestCommitThenMirror(t *testing.T) {
	commitFails := errors.New("pds refused")
	mirrorFails := errors.New("postgres refused")
	for _, tc := range []struct {
		name                 string
		commitErr, mirrorErr error
		wantErr              error
		wantMirrored         bool
		wantRepairs          int
	}{
		{name: "failed commit skips the mirror", commitErr: commitFails, wantErr: commitFails},
		{name: "mirror receives the commit", wantMirrored: true},
		{name: "failed mirror still reports the commit and asks for one repair", mirrorErr: mirrorFails, wantMirrored: true, wantRepairs: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := tests.New(t)
			reader := client.Create(factories.User)
			dispatched := eventtest.New(client, eventtest.Only(events.ReaderNeedsSync{}))
			var mirrored string
			got, err := pds.CommitThenMirror(client.Context(), &reader, "save",
				func() (string, error) { return "at://did:plc:reader/blue.morgen.feed.save/3la", tc.commitErr },
				func(uri string) error { mirrored = uri; return tc.mirrorErr })
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantMirrored != (mirrored != "") {
				t.Fatalf("mirrored = %q, want mirror called = %v", mirrored, tc.wantMirrored)
			}
			if tc.wantErr == nil && got != mirrored {
				t.Fatalf("result = %q, want the commit result %q", got, mirrored)
			}
			dispatched.AssertDispatchedTimes[events.ReaderNeedsSync](tc.wantRepairs)
			if tc.wantRepairs > 0 {
				dispatched.AssertDispatched(func(e events.ReaderNeedsSync) bool {
					return e.UserID == reader.ID && e.Trigger == events.SyncRepair
				})
			}
			if tc.mirrorErr != nil {
				client.AssertReported(tc.mirrorErr)
			} else {
				client.AssertNothingReported()
			}
		})
	}
}

func TestCommitThenMirrorReportsTheCommitWhenTheRepairDispatchFailsToo(t *testing.T) {
	client := tests.New(t)
	missing := models.User{ID: 999999}
	mirrorFails := errors.New("postgres refused")

	got, err := pds.CommitThenMirror(client.Context(), &missing, "save",
		func() (string, error) { return "at://did:plc:reader/blue.morgen.feed.save/3la", nil },
		func(string) error { return mirrorFails })

	if err != nil || got != "at://did:plc:reader/blue.morgen.feed.save/3la" {
		t.Fatalf("result = %q, %v, want the committed write reported as success", got, err)
	}
	client.AssertReported(mirrorFails)
}
