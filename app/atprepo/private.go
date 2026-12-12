package atprepo

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/bluesky-social/indigo/atproto/atclient"
	"github.com/bluesky-social/indigo/atproto/syntax"

	"app/atsession"
)

var ErrSplitWrite = errors.New("one commit cannot write both private and public records")

type Private struct {
	SessionWriter
	Space       SpaceWriter
	Collections []syntax.NSID
}

func (p Private) inSpace(collection syntax.NSID) bool {
	return slices.Contains(p.Collections, collection)
}

func (p Private) CreateRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, record map[string]any) (*RecordRef, error) {
	if p.inSpace(collection) {
		return p.Space.CreateRecord(ctx, sess, collection, record)
	}
	return p.SessionWriter.CreateRecord(ctx, sess, collection, record)
}

func (p Private) PutRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey string, record map[string]any) (*RecordRef, error) {
	if p.inSpace(collection) {
		return p.Space.PutRecord(ctx, sess, collection, rkey, record)
	}
	return p.SessionWriter.PutRecord(ctx, sess, collection, rkey, record)
}

func (p Private) DeleteRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey string) error {
	if p.inSpace(collection) {
		return p.Space.DeleteRecord(ctx, sess, collection, rkey)
	}
	return p.SessionWriter.DeleteRecord(ctx, sess, collection, rkey)
}

func (p Private) GetRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey syntax.RecordKey) (*ListedRecord, error) {
	if p.inSpace(collection) {
		return p.Space.GetRecord(ctx, sess, collection, rkey)
	}
	return p.SessionWriter.GetRecord(ctx, sess, collection, rkey)
}

func (p Private) ListRecords(ctx context.Context, sess *atsession.Session, collection syntax.NSID) ([]ListedRecord, error) {
	if p.inSpace(collection) {
		return p.Space.ListRecords(ctx, sess, collection)
	}
	return p.SessionWriter.ListRecords(ctx, sess, collection)
}

func (p Private) ApplyWrites(ctx context.Context, sess *atsession.Session, writes []RecordWrite) ([]*RecordRef, error) {
	private, err := p.batchInSpace(writes)
	if err != nil {
		return nil, err
	}
	if private {
		return p.Space.ApplyWrites(ctx, sess, writes)
	}
	return p.SessionWriter.ApplyWrites(ctx, sess, writes)
}

func (p Private) batchInSpace(writes []RecordWrite) (bool, error) {
	private := 0
	for _, write := range writes {
		if p.inSpace(write.Collection) {
			private++
		}
	}
	if private > 0 && private < len(writes) {
		return false, ErrSplitWrite
	}
	return private > 0, nil
}

func (p Private) GetLatestCommit(ctx context.Context, sess *atsession.Session, collection syntax.NSID) (string, error) {
	if p.inSpace(collection) {
		return p.Space.GetLatestCommit(ctx, sess)
	}
	return p.SessionWriter.GetLatestCommit(ctx, sess, collection)
}

func (p Private) CreateRecordIfCommit(ctx context.Context, sess *atsession.Session, collection syntax.NSID, record map[string]any, commit string) (*RecordRef, error) {
	if !p.inSpace(collection) {
		return p.SessionWriter.CreateRecordIfCommit(ctx, sess, collection, record, commit)
	}
	if err := p.spaceUnchangedSince(ctx, sess, commit); err != nil {
		return nil, err
	}
	return p.Space.CreateRecord(ctx, sess, collection, record)
}

func (p Private) ApplyWritesIfCommit(ctx context.Context, sess *atsession.Session, writes []RecordWrite, commit string) ([]*RecordRef, error) {
	private, err := p.batchInSpace(writes)
	if err != nil {
		return nil, err
	}
	if !private {
		return p.SessionWriter.ApplyWritesIfCommit(ctx, sess, writes, commit)
	}
	if err := p.spaceUnchangedSince(ctx, sess, commit); err != nil {
		return nil, err
	}
	return p.Space.ApplyWrites(ctx, sess, writes)
}

func (p Private) PutRecordIfCID(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey string, record map[string]any, cid string) (*RecordRef, error) {
	if !p.inSpace(collection) {
		return p.SessionWriter.PutRecordIfCID(ctx, sess, collection, rkey, record, cid)
	}
	current, err := p.Space.GetRecord(ctx, sess, collection, syntax.RecordKey(rkey))
	if IsAPIError(err, "RecordNotFound") || (err == nil && current.CID != cid) {
		return nil, ErrInvalidSwap
	}
	if err != nil {
		return nil, err
	}
	return p.Space.PutRecord(ctx, sess, collection, rkey, record)
}

func (p Private) spaceUnchangedSince(ctx context.Context, sess *atsession.Session, commit string) error {
	head, err := p.Space.GetLatestCommit(ctx, sess)
	if err != nil {
		return err
	}
	if head != commit {
		return ErrInvalidSwap
	}
	return nil
}

var ErrInvalidSwap = &atclient.APIError{StatusCode: http.StatusBadRequest, Name: "InvalidSwap", Message: "the space changed since it was read"}
