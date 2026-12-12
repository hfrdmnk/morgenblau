package pds

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/db"

	"app/atprepo"
	"app/atsession"
	"app/lexicon"
	"app/models"
	"app/services"
)

var personalSpace = atprepo.SpaceWriter{Type: lexicon.Personal, Skey: "self"}

var privateCollections = []syntax.NSID{lexicon.Subscription, lexicon.Save}

type StoreRepo interface {
	ConditionalRepo
	ApplyWritesIfCommit(ctx context.Context, sess *atsession.Session, writes []atprepo.RecordWrite, commit string) ([]*atprepo.RecordRef, error)
}

func StorageOf(reader *models.User) string {
	if reader.Storage == nil {
		return ""
	}
	return *reader.Storage
}

func DecideStorage(ctx context.Context, reader *models.User, sess *atsession.Session) (string, error) {
	storage, err := storageOnHost(ctx, sess)
	if err != nil {
		slog.WarnContext(ctx, "storage: no clear answer from the reader's host; writing public and asking again next time", "user", reader.ID, "err", err)
		return models.StoragePublic, nil
	}
	if _, err := db.Table("users").WhereEq("id", reader.ID).WhereGroup(func(q *db.Query) *db.Query {
		return q.WhereNull("storage").OrWhereEq("storage", models.StoragePublic)
	}).Update(ctx, db.Values{"storage": storage}); err != nil {
		return "", err
	}
	current, err := db.Table("users").WhereEq("id", reader.ID).Value[*string](ctx, "storage")
	if err != nil {
		return "", err
	}
	reader.Storage = current
	return StorageOf(reader), nil
}

func storageOnHost(ctx context.Context, sess *atsession.Session) (string, error) {
	account, err := services.From(ctx).Identity.LookupDID(ctx, sess.Data.AccountDID)
	if err != nil {
		return "", fmt.Errorf("resolve the reader's DID: %w", err)
	}
	if _, ok := account.Keys["atproto_kem"]; !ok {
		return models.StoragePublic, nil
	}
	support, err := personalSpace.Probe(ctx, sess)
	if err != nil {
		return "", fmt.Errorf("check private storage: %w", err)
	}
	if support == atprepo.SpaceUnsupported {
		return models.StoragePublic, nil
	}
	public, err := hasPublicRecords(ctx, sess)
	if err != nil {
		return "", fmt.Errorf("check public records: %w", err)
	}
	if public {
		return models.StorageSwitchable, nil
	}
	if support == atprepo.SpaceMissing {
		if err := personalSpace.CreateSpace(ctx, sess); err != nil {
			return "", fmt.Errorf("create private storage: %w", err)
		}
	}
	return models.StoragePrivate, nil
}

func hasPublicRecords(ctx context.Context, sess *atsession.Session) (bool, error) {
	for _, collection := range privateCollections {
		found, err := (atprepo.SessionWriter{}).HasRecords(ctx, sess, collection)
		if err != nil || found {
			return found, err
		}
	}
	return false, nil
}

type ReaderRepo struct {
	Reader *models.User
}

func (r ReaderRepo) store(ctx context.Context, sess *atsession.Session) (StoreRepo, error) {
	storage := StorageOf(r.Reader)
	if storage == "" {
		var err error
		if storage, err = DecideStorage(ctx, r.Reader, sess); err != nil {
			return nil, err
		}
	}
	private := atprepo.Private{Space: personalSpace, Collections: privateCollections}
	switch storage {
	case models.StoragePrivate:
		return private, nil
	case models.StorageMoving:
		return movingRepo{Private: private, reader: r.Reader}, nil
	}
	return atprepo.SessionWriter{}, nil
}

func (r ReaderRepo) CreateRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, record map[string]any) (*atprepo.RecordRef, error) {
	store, err := r.store(ctx, sess)
	if err != nil {
		return nil, err
	}
	return store.CreateRecord(ctx, sess, collection, record)
}

func (r ReaderRepo) PutRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey string, record map[string]any) (*atprepo.RecordRef, error) {
	store, err := r.store(ctx, sess)
	if err != nil {
		return nil, err
	}
	return store.PutRecord(ctx, sess, collection, rkey, record)
}

func (r ReaderRepo) DeleteRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey string) error {
	store, err := r.store(ctx, sess)
	if err != nil {
		return err
	}
	return store.DeleteRecord(ctx, sess, collection, rkey)
}

func (r ReaderRepo) ApplyWrites(ctx context.Context, sess *atsession.Session, writes []atprepo.RecordWrite) ([]*atprepo.RecordRef, error) {
	store, err := r.store(ctx, sess)
	if err != nil {
		return nil, err
	}
	return store.ApplyWrites(ctx, sess, writes)
}

func (r ReaderRepo) GetRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey syntax.RecordKey) (*atprepo.ListedRecord, error) {
	store, err := r.store(ctx, sess)
	if err != nil {
		return nil, err
	}
	return store.GetRecord(ctx, sess, collection, rkey)
}

func (r ReaderRepo) ListRecords(ctx context.Context, sess *atsession.Session, collection syntax.NSID) ([]atprepo.ListedRecord, error) {
	store, err := r.store(ctx, sess)
	if err != nil {
		return nil, err
	}
	return store.ListRecords(ctx, sess, collection)
}

func (r ReaderRepo) PutRecordIfCID(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey string, record map[string]any, cid string) (*atprepo.RecordRef, error) {
	store, err := r.store(ctx, sess)
	if err != nil {
		return nil, err
	}
	return store.PutRecordIfCID(ctx, sess, collection, rkey, record, cid)
}

func (r ReaderRepo) CreateRecordIfCommit(ctx context.Context, sess *atsession.Session, collection syntax.NSID, record map[string]any, commit string) (*atprepo.RecordRef, error) {
	store, err := r.store(ctx, sess)
	if err != nil {
		return nil, err
	}
	return store.CreateRecordIfCommit(ctx, sess, collection, record, commit)
}

func (r ReaderRepo) GetLatestCommit(ctx context.Context, sess *atsession.Session, collection syntax.NSID) (string, error) {
	store, err := r.store(ctx, sess)
	if err != nil {
		return "", err
	}
	return store.GetLatestCommit(ctx, sess, collection)
}

func (r ReaderRepo) ApplyWritesIfCommit(ctx context.Context, sess *atsession.Session, writes []atprepo.RecordWrite, commit string) ([]*atprepo.RecordRef, error) {
	store, err := r.store(ctx, sess)
	if err != nil {
		return nil, err
	}
	return store.ApplyWritesIfCommit(ctx, sess, writes, commit)
}
