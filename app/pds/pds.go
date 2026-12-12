package pds

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"

	"github.com/bluesky-social/indigo/atproto/syntax"
	laravel "go.laravel.com"
	"go.laravel.com/event"
	"go.laravel.com/web"

	"app/atprepo"
	"app/atsession"
	"app/events"
	"app/models"
)

type Repo interface {
	atprepo.Writer
	atprepo.AtomicWriter
	atprepo.Lister
	atprepo.RecordGetter
	PutRecordIfCID(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey string, record map[string]any, cid string) (*atprepo.RecordRef, error)
}

type ConditionalRepo interface {
	Repo
	CreateRecordIfCommit(ctx context.Context, sess *atsession.Session, collection syntax.NSID, record map[string]any, commit string) (*atprepo.RecordRef, error)
	GetLatestCommit(ctx context.Context, sess *atsession.Session, collection syntax.NSID) (string, error)
}

var ErrCommitAlreadySpent = errors.New("PDS commit refused: a mutation request makes at most one")

var ErrPartlyCommitted = errors.New("the first of two PDS commits landed and the second failed")

type budgetKey struct{}

func WithBudget(ctx context.Context) context.Context {
	return WithBudgetOf(ctx, 1)
}

func WithBudgetOf(ctx context.Context, commits int64) context.Context {
	remaining := new(atomic.Int64)
	remaining.Store(commits)
	return context.WithValue(ctx, budgetKey{}, remaining)
}

type OneCommitPerRequest struct{}

func (OneCommitPerRequest) Handle(r *web.Request, next web.Next) *web.Response {
	return next(r.WithContext(WithBudget(r.Context())))
}

type Gate struct {
	Repo ConditionalRepo
}

func spend(ctx context.Context) error {
	remaining, _ := ctx.Value(budgetKey{}).(*atomic.Int64)
	if remaining == nil || remaining.Add(-1) < 0 {
		return ErrCommitAlreadySpent
	}
	return nil
}

func refund(ctx context.Context) {
	if remaining, _ := ctx.Value(budgetKey{}).(*atomic.Int64); remaining != nil {
		remaining.Add(1)
	}
}

func (g Gate) CreateRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, record map[string]any) (*atprepo.RecordRef, error) {
	if err := spend(ctx); err != nil {
		return nil, err
	}
	return g.Repo.CreateRecord(ctx, sess, collection, record)
}

func (g Gate) PutRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey string, record map[string]any) (*atprepo.RecordRef, error) {
	if err := spend(ctx); err != nil {
		return nil, err
	}
	return g.Repo.PutRecord(ctx, sess, collection, rkey, record)
}

func (g Gate) PutRecordIfCID(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey string, record map[string]any, cid string) (*atprepo.RecordRef, error) {
	if err := spend(ctx); err != nil {
		return nil, err
	}
	return g.Repo.PutRecordIfCID(ctx, sess, collection, rkey, record, cid)
}

func (g Gate) CreateRecordIfCommit(ctx context.Context, sess *atsession.Session, collection syntax.NSID, record map[string]any, commit string) (*atprepo.RecordRef, error) {
	if err := spend(ctx); err != nil {
		return nil, err
	}
	return g.Repo.CreateRecordIfCommit(ctx, sess, collection, record, commit)
}

func (g Gate) DeleteRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey string) error {
	if err := spend(ctx); err != nil {
		return err
	}
	return g.Repo.DeleteRecord(ctx, sess, collection, rkey)
}

func (g Gate) ApplyWrites(ctx context.Context, sess *atsession.Session, writes []atprepo.RecordWrite) ([]*atprepo.RecordRef, error) {
	if err := spend(ctx); err != nil {
		return nil, err
	}
	refs, err := g.Repo.ApplyWrites(ctx, sess, writes)
	if errors.Is(err, atprepo.ErrSplitWrite) {
		refund(ctx)
	}
	return refs, err
}

func ApplyWritesInTurn(ctx context.Context, sess *atsession.Session, repo Repo, first, then []atprepo.RecordWrite) ([]*atprepo.RecordRef, error) {
	refs, err := repo.ApplyWrites(ctx, sess, slices.Concat(first, then))
	if !errors.Is(err, atprepo.ErrSplitWrite) {
		return refs, err
	}
	firstRefs, err := repo.ApplyWrites(ctx, sess, first)
	if err != nil {
		return nil, err
	}
	refund(ctx)
	thenRefs, err := repo.ApplyWrites(ctx, sess, then)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPartlyCommitted, err)
	}
	return slices.Concat(firstRefs, thenRefs), nil
}

func (g Gate) ListRecords(ctx context.Context, sess *atsession.Session, collection syntax.NSID) ([]atprepo.ListedRecord, error) {
	return g.Repo.ListRecords(ctx, sess, collection)
}

func (g Gate) GetRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey syntax.RecordKey) (*atprepo.ListedRecord, error) {
	return g.Repo.GetRecord(ctx, sess, collection, rkey)
}

func (g Gate) GetLatestCommit(ctx context.Context, sess *atsession.Session, collection syntax.NSID) (string, error) {
	return g.Repo.GetLatestCommit(ctx, sess, collection)
}

func CommitThenMirror[T any](ctx context.Context, reader *models.User, op string, commit func() (T, error), mirror func(T) error) (T, error) {
	out, err := commit()
	if errors.Is(err, ErrPartlyCommitted) {
		repair(ctx, reader, op+" second commit", err)
	}
	if err != nil {
		return out, err
	}
	if err := mirror(out); err != nil {
		repair(ctx, reader, op+" mirror write", err)
	}
	return out, nil
}

func repair(ctx context.Context, reader *models.User, op string, err error) {
	laravel.Report(ctx, fmt.Errorf("%s failed; reconciling from the PDS: %w", op, err))
	if err := event.Dispatch(ctx, events.ReaderNeedsSync{UserID: reader.ID, Trigger: events.SyncRepair}); err != nil {
		laravel.Report(ctx, fmt.Errorf("%s repair dispatch failed; the local index stays stale until the next sync: %w", op, err))
	}
}
