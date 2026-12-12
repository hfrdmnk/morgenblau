package actions

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/bluesky-social/indigo/atproto/syntax"

	"app/atprepo"
	"app/atsession"
	"app/lexicon"
	"app/standardfeed"
)

const (
	existenceCollection = "blue.morgen.test.existence"
	sidecarCollection   = "blue.morgen.test.sidecar"
	testPublication     = "at://did:plc:publisher/site.standard.publication/3pub"
)

type fakeRepo struct {
	listed              map[string][]atprepo.ListedRecord
	listErr             error
	applyErr            error
	applyAfterCommitErr error
	putErr              error
	getErr              error

	applyCalls, creates, getCalls int
	applied                       []atprepo.RecordWrite
	puts                          []string
}

func (f *fakeRepo) uri(collection, rkey string) string {
	return "at://did:plc:reader/" + collection + "/" + rkey
}

func (f *fakeRepo) CreateRecord(_ context.Context, _ *atsession.Session, collection syntax.NSID, _ map[string]any) (*atprepo.RecordRef, error) {
	f.creates++
	return &atprepo.RecordRef{URI: f.uri(collection.String(), "3created")}, nil
}

func (f *fakeRepo) PutRecord(_ context.Context, _ *atsession.Session, collection syntax.NSID, rkey string, _ map[string]any) (*atprepo.RecordRef, error) {
	if f.putErr != nil {
		return nil, f.putErr
	}
	f.puts = append(f.puts, rkey)
	return &atprepo.RecordRef{URI: f.uri(collection.String(), rkey)}, nil
}

func (f *fakeRepo) PutRecordIfCID(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey string, record map[string]any, _ string) (*atprepo.RecordRef, error) {
	return f.PutRecord(ctx, sess, collection, rkey, record)
}

func (f *fakeRepo) DeleteRecord(context.Context, *atsession.Session, syntax.NSID, string) error {
	return errors.New("single deletes are not expected")
}

func (f *fakeRepo) ApplyWrites(_ context.Context, _ *atsession.Session, writes []atprepo.RecordWrite) ([]*atprepo.RecordRef, error) {
	f.applyCalls++
	if f.applyErr != nil {
		return nil, f.applyErr
	}
	f.applied = append(f.applied, writes...)
	if f.listed == nil {
		f.listed = map[string][]atprepo.ListedRecord{}
	}
	for _, write := range writes {
		if !write.Delete {
			f.listed[write.Collection.String()] = append(f.listed[write.Collection.String()], atprepo.ListedRecord{URI: f.uri(write.Collection.String(), write.Rkey.String()), CID: "bafy-" + write.Rkey.String(), Value: write.Record})
		}
	}
	if f.applyAfterCommitErr != nil {
		return nil, f.applyAfterCommitErr
	}
	return nil, nil
}

func (f *fakeRepo) ListRecords(_ context.Context, _ *atsession.Session, collection syntax.NSID) ([]atprepo.ListedRecord, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.listed[collection.String()], nil
}

func (f *fakeRepo) GetRecord(_ context.Context, _ *atsession.Session, collection syntax.NSID, rkey syntax.RecordKey) (*atprepo.ListedRecord, error) {
	f.getCalls++
	if f.getErr != nil {
		return nil, f.getErr
	}
	for _, record := range f.listed[collection.String()] {
		if record.URI == f.uri(collection.String(), rkey.String()) {
			return &record, nil
		}
	}
	return nil, errors.New("RecordNotFound")
}

func (f *fakeRepo) deletes() []string {
	var out []string
	for _, write := range f.applied {
		if write.Delete {
			out = append(out, write.Collection.String()+"/"+write.Rkey.String())
		}
	}
	return out
}

func testSession() *atsession.Session {
	return &atsession.Session{Data: &atsession.Data{AccountDID: "did:plc:reader", SessionID: "sid-1"}}
}

func standardDeleteRepo() *fakeRepo {
	return &fakeRepo{listed: map[string][]atprepo.ListedRecord{
		standardfeed.CollectionSubscription: {
			{URI: "at://did:plc:reader/" + standardfeed.CollectionSubscription + "/3a", Value: map[string]any{"publication": testPublication}},
			{URI: "at://did:plc:reader/" + standardfeed.CollectionSubscription + "/3b", Value: map[string]any{"publication": testPublication}},
			{URI: "at://did:plc:reader/" + standardfeed.CollectionSubscription + "/3c", Value: map[string]any{"publication": "at://did:plc:other/site.standard.publication/3x"}},
		},
		lexicon.Subscription: {
			{URI: "at://did:plc:reader/" + lexicon.Subscription + "/3side", Value: map[string]any{}},
		},
	}}
}

func assertUpstream(t *testing.T, err error) {
	t.Helper()
	var failure *Failure
	if !errors.As(err, &failure) || failure.Status != http.StatusBadGateway {
		t.Fatalf("err = %v, want a 502 failure", err)
	}
}

func TestDeletingAStandardSubscriptionRemovesDuplicatesAndTheSidecarInOneCommit(t *testing.T) {
	repo := standardDeleteRepo()

	if err := deleteStandardSubscription(context.Background(), testSession(), repo, testPublication, "3side"); err != nil {
		t.Fatal(err)
	}

	want := []string{standardfeed.CollectionSubscription + "/3a", standardfeed.CollectionSubscription + "/3b", lexicon.Subscription + "/3side"}
	if repo.applyCalls != 1 || !slices.Equal(repo.deletes(), want) {
		t.Fatalf("applyWrites calls = %d, deletes = %v; want one commit deleting %v", repo.applyCalls, repo.deletes(), want)
	}
}

func TestDeletingAStandardSubscriptionSkipsASidecarThePDSNoLongerHolds(t *testing.T) {
	repo := standardDeleteRepo()

	if err := deleteStandardSubscription(context.Background(), testSession(), repo, testPublication, "3gone"); err != nil {
		t.Fatal(err)
	}

	if want := []string{standardfeed.CollectionSubscription + "/3a", standardfeed.CollectionSubscription + "/3b"}; !slices.Equal(repo.deletes(), want) {
		t.Fatalf("deletes = %v, want %v: deleting a record the PDS no longer holds fails the whole applyWrites", repo.deletes(), want)
	}
}

func TestAFailedStandardDeleteCommitsNothing(t *testing.T) {
	repo := standardDeleteRepo()
	repo.applyErr = errors.New("pds down")

	assertUpstream(t, deleteStandardSubscription(context.Background(), testSession(), repo, testPublication, "3side"))

	if len(repo.applied) != 0 {
		t.Errorf("applied = %v", repo.applied)
	}
}

func TestAStandardDeleteThatCannotListIsAnUpstreamFailure(t *testing.T) {
	repo := standardDeleteRepo()
	repo.listErr = errors.New("pds down")

	assertUpstream(t, deleteStandardSubscription(context.Background(), testSession(), repo, testPublication, "3side"))

	if repo.applyCalls != 0 {
		t.Errorf("applyWrites calls = %d, want none", repo.applyCalls)
	}
}

func TestAStandardDeleteWithNothingLeftCommitsNothing(t *testing.T) {
	repo := &fakeRepo{}

	if err := deleteStandardSubscription(context.Background(), testSession(), repo, testPublication, "3side"); err != nil {
		t.Fatal(err)
	}

	if repo.applyCalls != 0 {
		t.Errorf("applyWrites calls = %d, want none", repo.applyCalls)
	}
}

func TestAnExistenceOnlyPairCreatesTheExistenceRecord(t *testing.T) {
	repo := &fakeRepo{}

	result, err := writeSidecarPair(context.Background(), testSession(), repo, sidecarWriteSpec{
		Existence:           map[string]any{"subject": "example"},
		ExistenceCollection: existenceCollection,
		ExistenceRkey:       "3exist",
	})
	if err != nil {
		t.Fatal(err)
	}

	if repo.applyCalls != 1 || len(repo.applied) != 1 || result.ExistenceRef == nil || result.ExistenceRef.URI != repo.uri(existenceCollection, "3exist") || result.SidecarRkey != "" {
		t.Errorf("applied = %v, result = %+v", repo.applied, result)
	}
}

func TestAnExistenceAndSidecarPairIsOneAtomicWrite(t *testing.T) {
	repo := &fakeRepo{}

	result, err := writeSidecarPair(context.Background(), testSession(), repo, sidecarWriteSpec{
		Existence:           map[string]any{"subject": "example"},
		ExistenceCollection: existenceCollection,
		ExistenceRkey:       "3exist",
		Sidecar:             map[string]any{"note": "extra"},
		SidecarCollection:   sidecarCollection,
		SidecarCreateRkey:   "3side",
	})
	if err != nil {
		t.Fatal(err)
	}

	if repo.applyCalls != 1 || repo.creates != 0 || len(repo.applied) != 2 || repo.applied[0].Collection != sidecarCollection || repo.applied[1].Collection != existenceCollection {
		t.Fatalf("applyWrites = %d, creates = %d, applied = %v", repo.applyCalls, repo.creates, repo.applied)
	}
	if result.ExistenceRef.URI != repo.uri(existenceCollection, "3exist") || result.SidecarRkey != "3side" {
		t.Errorf("result = %+v", result)
	}
}

func TestASidecarWithoutAKnownRkeyIsCreated(t *testing.T) {
	repo := &fakeRepo{}

	result, err := writeSidecarPair(context.Background(), testSession(), repo, sidecarWriteSpec{Sidecar: map[string]any{"note": "extra"}, SidecarCollection: sidecarCollection})
	if err != nil {
		t.Fatal(err)
	}

	if repo.creates != 1 || result.SidecarRkey != "3created" {
		t.Errorf("creates = %d, result = %+v", repo.creates, result)
	}
}

func TestASidecarWithAKnownRkeyIsPut(t *testing.T) {
	repo := &fakeRepo{}

	result, err := writeSidecarPair(context.Background(), testSession(), repo, sidecarWriteSpec{Sidecar: map[string]any{"note": "extra"}, SidecarCollection: sidecarCollection, ExistingSidecarRkey: "3existing"})
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(repo.puts, []string{"3existing"}) || result.SidecarRkey != "3existing" {
		t.Errorf("puts = %v, result = %+v", repo.puts, result)
	}
}

func TestAFailedAtomicWriteReportsNoExistenceRecord(t *testing.T) {
	repo := &fakeRepo{applyErr: errors.New("pds down")}

	result, err := writeSidecarPair(context.Background(), testSession(), repo, sidecarWriteSpec{
		Existence: map[string]any{"subject": "example"}, ExistenceCollection: existenceCollection, ExistenceRkey: "3exist",
		Sidecar: map[string]any{"note": "extra"}, SidecarCollection: sidecarCollection, SidecarCreateRkey: "3side",
	})

	assertUpstream(t, err)
	if result.ExistenceRef != nil || len(repo.applied) != 0 || repo.creates != 0 {
		t.Errorf("result = %+v, applied = %v, creates = %d", result, repo.applied, repo.creates)
	}
}

func TestAnAmbiguousCommitIsConfirmedByRereadingBothRecords(t *testing.T) {
	repo := &fakeRepo{applyAfterCommitErr: errors.New("connection lost after commit")}

	result, err := writeSidecarPair(context.Background(), testSession(), repo, sidecarWriteSpec{
		Existence: map[string]any{"subject": "example"}, ExistenceCollection: existenceCollection, ExistenceRkey: "3exist",
		Sidecar: map[string]any{"note": "extra"}, SidecarCollection: sidecarCollection, SidecarCreateRkey: "3side",
	})
	if err != nil {
		t.Fatal(err)
	}

	if result.ExistenceRef == nil || result.ExistenceRef.URI != repo.uri(existenceCollection, "3exist") || result.SidecarRkey != "3side" {
		t.Errorf("result = %+v, want refs for both committed records", result)
	}
	if repo.getCalls != 2 {
		t.Errorf("GetRecord calls = %d, want one readback per record", repo.getCalls)
	}
}

func TestAnUnconfirmableCommitIsReportedAsUnconfirmed(t *testing.T) {
	repo := &fakeRepo{applyAfterCommitErr: errors.New("connection lost after commit"), getErr: errors.New("readback unavailable")}

	_, err := writeSidecarPair(context.Background(), testSession(), repo, sidecarWriteSpec{
		Existence: map[string]any{"subject": "example"}, ExistenceCollection: existenceCollection, ExistenceRkey: "3exist",
		Sidecar: map[string]any{"note": "extra"}, SidecarCollection: sidecarCollection, SidecarCreateRkey: "3side",
	})

	assertUpstream(t, err)
	if err.Error() != "could not confirm whether the PDS write committed" {
		t.Errorf("err = %v", err)
	}
}

func TestAFailedSidecarPutIsAnUpstreamFailure(t *testing.T) {
	repo := &fakeRepo{putErr: errors.New("pds down")}

	_, err := writeSidecarPair(context.Background(), testSession(), repo, sidecarWriteSpec{Sidecar: map[string]any{"note": "extra"}, SidecarCollection: sidecarCollection, ExistingSidecarRkey: "3existing"})

	assertUpstream(t, err)
}
