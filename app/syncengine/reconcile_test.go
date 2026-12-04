package syncengine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

var snapshotAt = time.Date(2026, 7, 20, 12, 0, 0, 0, time.UTC)

type coreRow struct {
	rkey      string
	updatedAt time.Time
	version   int
}

type txKey struct{}

type coreHarness struct {
	local       []coreRow
	baseline    []coreRow
	desiredKeys []string
	snapshotErr error
	upsertFail  map[string]error
	deleteFail  map[string]error

	ops           []string
	snapshotInTx  bool
	snapshotCalls int
}

func (h *coreHarness) pass() reconcilePass[coreRow] {
	p := reconcilePass[coreRow]{
		collection: "testcollection",
		snapshotAt: snapshotAt,
		snapshot: func(ctx context.Context) ([]coreRow, error) {
			h.snapshotCalls++
			h.snapshotInTx = ctx.Value(txKey{}) != nil
			if h.snapshotErr != nil {
				return nil, h.snapshotErr
			}
			return h.local, nil
		},
		rkeyOf:               func(r coreRow) string { return r.rkey },
		updatedAtOf:          func(r coreRow) time.Time { return r.updatedAt },
		changedSinceSnapshot: func(current, baseline coreRow) bool { return current.version != baseline.version },
		deleteRow: func(_ context.Context, rkey string) error {
			h.ops = append(h.ops, "delete:"+rkey)
			return h.deleteFail[rkey]
		},
		baseline: h.baseline,
	}
	if p.baseline == nil {
		p.baseline = h.local
	}
	for _, k := range h.desiredKeys {
		p.desired = append(p.desired, desiredRow{
			rkey: k,
			write: func(context.Context) error {
				h.ops = append(h.ops, "upsert:"+k)
				return h.upsertFail[k]
			},
		})
	}
	return p
}

type txSpy struct {
	beginErr  error
	commitErr error
	inner     error
	opened    bool
}

func (t *txSpy) run(ctx context.Context, fn func(context.Context) error) error {
	if t.beginErr != nil {
		return t.beginErr
	}
	t.opened = true
	t.inner = fn(context.WithValue(ctx, txKey{}, true))
	if t.inner != nil {
		return t.inner
	}
	return t.commitErr
}

func assertOps(t *testing.T, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("ops = %v, want %v", got, want)
	}
}

func assertOpSet(t *testing.T, got []string, want ...string) {
	t.Helper()
	seen := map[string]int{}
	for _, op := range got {
		seen[op]++
	}
	for _, w := range want {
		if seen[w] != 1 {
			t.Fatalf("ops = %v, want exactly %v", got, want)
		}
		delete(seen, w)
	}
	if len(seen) != 0 {
		t.Fatalf("ops = %v, want exactly %v", got, want)
	}
}

func TestReconcileCollectionDeletesStaleAndUpsertsDesired(t *testing.T) {
	h := &coreHarness{local: []coreRow{{rkey: "a"}, {rkey: "b"}}, desiredKeys: []string{"b", "c"}}
	if _, err := reconcileCollection(context.Background(), (&txSpy{}).run, h.pass()); err != nil {
		t.Fatal(err)
	}
	assertOpSet(t, h.ops, "upsert:b", "upsert:c", "delete:a")
}

func TestReconcileCollectionWithNothingDesiredDeletesEveryLocalRow(t *testing.T) {
	h := &coreHarness{local: []coreRow{{rkey: "a"}, {rkey: "b"}}}
	if _, err := reconcileCollection(context.Background(), (&txSpy{}).run, h.pass()); err != nil {
		t.Fatal(err)
	}
	assertOpSet(t, h.ops, "delete:a", "delete:b")
}

func TestReconcileCollectionUpsertsInDesiredOrder(t *testing.T) {
	h := &coreHarness{desiredKeys: []string{"c", "a", "b"}}
	if _, err := reconcileCollection(context.Background(), (&txSpy{}).run, h.pass()); err != nil {
		t.Fatal(err)
	}
	assertOps(t, h.ops, "upsert:c", "upsert:a", "upsert:b")
}

func TestReconcileCollectionSparesARowInsertedDuringTheListing(t *testing.T) {
	h := &coreHarness{local: []coreRow{{rkey: "a"}, {rkey: "b"}}, baseline: []coreRow{{rkey: "b"}}}
	if _, err := reconcileCollection(context.Background(), (&txSpy{}).run, h.pass()); err != nil {
		t.Fatal(err)
	}
	assertOps(t, h.ops, "delete:b")
}

func TestReconcileCollectionDoesNotResurrectARowDeletedDuringTheListing(t *testing.T) {
	h := &coreHarness{local: []coreRow{}, baseline: []coreRow{{rkey: "a"}}, desiredKeys: []string{"a", "c"}}
	if _, err := reconcileCollection(context.Background(), (&txSpy{}).run, h.pass()); err != nil {
		t.Fatal(err)
	}
	assertOps(t, h.ops, "upsert:c")
}

func TestReconcileCollectionSparesARowUpdatedAfterTheSnapshot(t *testing.T) {
	h := &coreHarness{
		local:       []coreRow{{rkey: "a", updatedAt: snapshotAt.Add(time.Second)}},
		baseline:    []coreRow{{rkey: "a", updatedAt: snapshotAt.Add(time.Second)}},
		desiredKeys: []string{"a"},
	}
	if _, err := reconcileCollection(context.Background(), (&txSpy{}).run, h.pass()); err != nil {
		t.Fatal(err)
	}
	assertOps(t, h.ops)
}

func TestReconcileCollectionSparesARowChangedSinceTheBaselineEvenWithinTheSnapshotInstant(t *testing.T) {
	h := &coreHarness{
		local:       []coreRow{{rkey: "a", updatedAt: snapshotAt, version: 2}},
		baseline:    []coreRow{{rkey: "a", updatedAt: snapshotAt.Add(-time.Second), version: 1}},
		desiredKeys: []string{"a"},
	}
	if _, err := reconcileCollection(context.Background(), (&txSpy{}).run, h.pass()); err != nil {
		t.Fatal(err)
	}
	assertOps(t, h.ops)
}

func TestReconcileCollectionFailsThePassOnTheFirstFailedWrite(t *testing.T) {
	h := &coreHarness{
		local:       []coreRow{{rkey: "a"}, {rkey: "b"}},
		desiredKeys: []string{"c", "d"},
		upsertFail:  map[string]error{"c": errors.New("upsert boom")},
		deleteFail:  map[string]error{"a": errors.New("delete boom")},
	}
	tx := &txSpy{}
	if _, err := reconcileCollection(context.Background(), tx.run, h.pass()); err == nil {
		t.Fatal("reconcile returned nil despite a failed local write")
	}
	assertOps(t, h.ops, "delete:a")
	if tx.inner == nil {
		t.Error("the transaction closure returned nil, so the batch would commit despite the failed write")
	}
}

func TestReconcileCollectionSnapshotFailureWritesNothing(t *testing.T) {
	boom := errors.New("snapshot boom")
	h := &coreHarness{snapshotErr: boom, local: []coreRow{{rkey: "a"}}, desiredKeys: []string{"c"}}
	tx := &txSpy{}
	if _, err := reconcileCollection(context.Background(), tx.run, h.pass()); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
	assertOps(t, h.ops)
	if tx.inner == nil {
		t.Error("the transaction closure returned nil despite the failed read")
	}
}

func TestReconcileCollectionWritesNothingWhenTheTransactionDoesNotOpen(t *testing.T) {
	boom := errors.New("begin boom")
	h := &coreHarness{local: []coreRow{{rkey: "a"}}, desiredKeys: []string{"c"}}
	tx := &txSpy{beginErr: boom}
	if _, err := reconcileCollection(context.Background(), tx.run, h.pass()); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
	assertOps(t, h.ops)
	if tx.opened || h.snapshotCalls != 0 {
		t.Error("the pass ran although the transaction failed to open")
	}
}

func TestReconcileCollectionCommitProofOnlyAfterTheTransactionCommits(t *testing.T) {
	boom := errors.New("tx boom")
	cases := []struct {
		name string
		h    *coreHarness
		tx   *txSpy
	}{
		{"begin fails", &coreHarness{desiredKeys: []string{"c"}}, &txSpy{beginErr: boom}},
		{"a statement fails", &coreHarness{desiredKeys: []string{"c"}, upsertFail: map[string]error{"c": boom}}, &txSpy{}},
		{"commit fails after a clean closure", &coreHarness{desiredKeys: []string{"c"}}, &txSpy{commitErr: boom}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			proof, err := reconcileCollection(context.Background(), tc.tx.run, tc.h.pass())
			if !errors.Is(err, boom) {
				t.Fatalf("err = %v, want %v", err, boom)
			}
			if proof != nil {
				t.Fatal("reconcileCollection minted a commit proof for a transaction that did not commit (law 2)")
			}
		})
	}

	proof, err := reconcileCollection(context.Background(), (&txSpy{}).run, (&coreHarness{desiredKeys: []string{"c"}}).pass())
	if err != nil || proof == nil {
		t.Fatalf("committed pass: proof = %v, err = %v, want a proof", proof, err)
	}
}

func TestReconcileCollectionDeletesStaleRowsBeforeUpsertingDesiredOnes(t *testing.T) {
	h := &coreHarness{local: []coreRow{{rkey: "old"}}, desiredKeys: []string{"new"}}
	if _, err := reconcileCollection(context.Background(), (&txSpy{}).run, h.pass()); err != nil {
		t.Fatal(err)
	}
	if strings.Join(h.ops, ",") != "delete:old,upsert:new" {
		t.Fatalf("ops = %v, want [delete:old upsert:new]: a record recreated under a new rkey keeps its other unique keys, such as (user_id, feed_id), so its stale row must leave first", h.ops)
	}
}

func TestReconcileCollectionNamesTheFailedWrite(t *testing.T) {
	boom := errors.New("boom")
	for _, tc := range []struct {
		name string
		h    *coreHarness
		ops  []string
		want []string
	}{
		{"stale delete", &coreHarness{local: []coreRow{{rkey: "old"}}, desiredKeys: []string{"new"}, deleteFail: map[string]error{"old": boom}}, []string{"delete:old"}, []string{"testcollection", "delete", "old"}},
		{"desired upsert", &coreHarness{local: []coreRow{{rkey: "old"}}, desiredKeys: []string{"new"}, upsertFail: map[string]error{"new": boom}}, []string{"delete:old", "upsert:new"}, []string{"testcollection", "upsert", "new"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx := &txSpy{}
			_, err := reconcileCollection(context.Background(), tx.run, tc.h.pass())
			if !errors.Is(err, boom) {
				t.Fatalf("err = %v, want wrapped %v", err, boom)
			}
			for _, part := range tc.want {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("err = %q, want %q in it", err, part)
				}
			}
			assertOps(t, tc.h.ops, tc.ops...)
			if tx.inner == nil {
				t.Error("the transaction closure returned nil, so the stale delete would commit")
			}
		})
	}
}

func TestReconcileCollectionReadsItsSnapshotInsideTheTransaction(t *testing.T) {
	h := &coreHarness{local: []coreRow{{rkey: "a"}}, desiredKeys: []string{"c"}}
	if _, err := reconcileCollection(context.Background(), (&txSpy{}).run, h.pass()); err != nil {
		t.Fatal(err)
	}
	if !h.snapshotInTx {
		t.Error("the snapshot ran outside the transaction, so a mirror write could land between it and the deletes")
	}
}
