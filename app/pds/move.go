package pds

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/bluesky-social/indigo/atproto/atclient"
	"github.com/bluesky-social/indigo/atproto/syntax"
	laravel "go.laravel.com"
	"go.laravel.com/cache"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/event"

	"app/atprepo"
	"app/atsession"
	"app/events"
	"app/lexicon"
	"app/models"
)

const (
	moveBatch    = 200
	moveLockTTL  = 2 * time.Minute
	moveLockWait = time.Minute
)

var ErrMovePaused = errors.New("the reader's host asked the move to slow down")

func BeginMove(ctx context.Context, reader *models.User, sess *atsession.Session) error {
	if err := personalSpace.CreateSpace(ctx, sess); err != nil {
		return fmt.Errorf("create private storage: %w", err)
	}
	if _, err := db.Table("users").WhereEq("id", reader.ID).WhereIn("storage", []string{models.StorageSwitchable, models.StorageMoving}).
		Update(ctx, db.Values{"storage": models.StorageMoving}); err != nil {
		return err
	}
	reader.Storage = new(models.StorageMoving)
	return nil
}

func Move(ctx context.Context, reader *models.User, sess *atsession.Session, runID string) error {
	for {
		finished, err := moveStep(ctx, reader, sess, runID)
		var apiErr *atclient.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusTooManyRequests {
			return ErrMovePaused
		}
		if err != nil {
			return err
		}
		if finished {
			reader.Storage = new(models.StoragePrivate)
			if err := event.Dispatch(ctx, events.ReaderNeedsSync{UserID: reader.ID, Trigger: events.SyncRepair}); err != nil {
				laravel.Report(ctx, err)
			}
			return nil
		}
	}
}

type movePlan struct {
	copies   []atprepo.RecordWrite
	removals []atprepo.RecordWrite
	moved    int
}

func moveStep(ctx context.Context, reader *models.User, sess *atsession.Session, runID string) (bool, error) {
	unlock, err := lockMove(ctx, reader)
	if err != nil {
		return false, err
	}
	defer unlock()
	plan, err := planMove(ctx, reader, sess)
	if err != nil {
		return false, err
	}
	if _, err := db.Table("sync_runs").WhereEq("id", runID).Update(ctx, db.Values{
		"status":     models.SyncRunRunning,
		"moved":      plan.moved,
		"total":      plan.moved + len(plan.copies),
		"updated_at": date.Now(ctx),
	}); err != nil {
		return false, err
	}
	switch {
	case len(plan.removals) > 0:
		_, err := atprepo.SessionWriter{}.ApplyWrites(ctx, sess, plan.removals[:min(moveBatch, len(plan.removals))])
		return false, err
	case len(plan.copies) > 0:
		batch := plan.copies[:min(moveBatch, len(plan.copies))]
		if _, err := personalSpace.ApplyWrites(ctx, sess, batch); err != nil {
			return false, err
		}
		return false, rememberMoved(ctx, reader.ID, batch)
	}
	return true, finishMove(ctx, reader, runID)
}

func planMove(ctx context.Context, reader *models.User, sess *atsession.Session) (movePlan, error) {
	var plan movePlan
	for _, collection := range privateCollections {
		public, err := (atprepo.SessionWriter{}).ListRecords(ctx, sess, collection)
		if err != nil {
			return plan, err
		}
		space, err := personalSpace.ListRecords(ctx, sess, collection)
		if err != nil {
			return plan, err
		}
		moved, err := movedRkeys(ctx, reader.ID, collection)
		if err != nil {
			return plan, err
		}
		plan.moved += len(moved)
		inSpace := rkeysOf(space)
		for _, record := range public {
			rkey := syntax.RecordKey(atprepo.RkeyFromATURI(record.URI))
			if inSpace[rkey] || moved[rkey] || lexicon.Readable(collection.String(), record.Value) != nil {
				plan.removals = append(plan.removals, atprepo.RecordWrite{Collection: collection, Rkey: rkey, Delete: true})
				continue
			}
			plan.copies = append(plan.copies, atprepo.RecordWrite{Collection: collection, Rkey: rkey, Record: record.Value})
		}
	}
	return plan, nil
}

func finishMove(ctx context.Context, reader *models.User, runID string) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := db.Table("users").WhereEq("id", reader.ID).WhereEq("storage", models.StorageMoving).
			Update(ctx, db.Values{"storage": models.StoragePrivate}); err != nil {
			return err
		}
		if _, err := db.Table("moved_records").WhereEq("user_id", reader.ID).Delete(ctx); err != nil {
			return err
		}
		now := date.Now(ctx)
		_, err := db.Table("sync_runs").WhereEq("id", runID).Update(ctx, db.Values{"status": models.SyncRunDone, "finished_at": now, "updated_at": now})
		return err
	})
}

func lockMove(ctx context.Context, reader *models.User) (func(), error) {
	lock := cache.Lock("private-move:"+reader.DID, moveLockTTL)
	if err := lock.Block(ctx, moveLockWait); err != nil {
		return nil, fmt.Errorf("lock the move: %w", err)
	}
	return func() {
		_, _ = lock.Release(context.WithoutCancel(ctx))
	}, nil
}

func rememberMoved(ctx context.Context, userID int64, writes []atprepo.RecordWrite) error {
	if len(writes) == 0 {
		return nil
	}
	now := date.Now(ctx)
	rows := make([]db.Values, 0, len(writes))
	for _, write := range writes {
		rows = append(rows, db.Values{"user_id": userID, "collection": write.Collection.String(), "rkey": write.Rkey.String(), "created_at": now, "updated_at": now})
	}
	_, err := db.Table("moved_records").InsertOrIgnore(ctx, rows...)
	return err
}

func movedRkeys(ctx context.Context, userID int64, collection syntax.NSID) (map[syntax.RecordKey]bool, error) {
	rkeys, err := db.Table("moved_records").WhereEq("user_id", userID).WhereEq("collection", collection.String()).Pluck[string](ctx, "rkey")
	if err != nil {
		return nil, err
	}
	out := make(map[syntax.RecordKey]bool, len(rkeys))
	for _, rkey := range rkeys {
		out[syntax.RecordKey(rkey)] = true
	}
	return out, nil
}

func rkeysOf(records []atprepo.ListedRecord) map[syntax.RecordKey]bool {
	out := make(map[syntax.RecordKey]bool, len(records))
	for _, record := range records {
		out[syntax.RecordKey(atprepo.RkeyFromATURI(record.URI))] = true
	}
	return out
}

type movingRepo struct {
	atprepo.Private
	reader *models.User
}

func keptPrivate(collection syntax.NSID) bool {
	return slices.Contains(privateCollections, collection)
}

func (m movingRepo) PutRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey string, record map[string]any) (*atprepo.RecordRef, error) {
	if !keptPrivate(collection) {
		return m.Private.PutRecord(ctx, sess, collection, rkey, record)
	}
	unlock, err := lockMove(ctx, m.reader)
	if err != nil {
		return nil, err
	}
	defer unlock()
	return m.Space.PutRecord(ctx, sess, collection, rkey, record)
}

func (m movingRepo) DeleteRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey string) error {
	if !keptPrivate(collection) {
		return m.Private.DeleteRecord(ctx, sess, collection, rkey)
	}
	unlock, err := lockMove(ctx, m.reader)
	if err != nil {
		return err
	}
	defer unlock()
	inSpace, err := m.inSpace(ctx, sess, collection, syntax.RecordKey(rkey))
	if err != nil {
		return err
	}
	if inSpace {
		if err := rememberMoved(ctx, m.reader.ID, []atprepo.RecordWrite{{Collection: collection, Rkey: syntax.RecordKey(rkey)}}); err != nil {
			return err
		}
		return m.Space.DeleteRecord(ctx, sess, collection, rkey)
	}
	return m.SessionWriter.DeleteRecord(ctx, sess, collection, rkey)
}

func (m movingRepo) inSpace(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey syntax.RecordKey) (bool, error) {
	_, err := m.Space.GetRecord(ctx, sess, collection, rkey)
	if atprepo.IsAPIError(err, "RecordNotFound") {
		return false, nil
	}
	return err == nil, err
}

func (m movingRepo) GetRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey syntax.RecordKey) (*atprepo.ListedRecord, error) {
	if !keptPrivate(collection) {
		return m.Private.GetRecord(ctx, sess, collection, rkey)
	}
	record, err := m.Space.GetRecord(ctx, sess, collection, rkey)
	if atprepo.IsAPIError(err, "RecordNotFound") {
		return m.SessionWriter.GetRecord(ctx, sess, collection, rkey)
	}
	return record, err
}

func (m movingRepo) ListRecords(ctx context.Context, sess *atsession.Session, collection syntax.NSID) ([]atprepo.ListedRecord, error) {
	if !keptPrivate(collection) {
		return m.Private.ListRecords(ctx, sess, collection)
	}
	space, err := m.Space.ListRecords(ctx, sess, collection)
	if err != nil {
		return nil, err
	}
	public, err := m.SessionWriter.ListRecords(ctx, sess, collection)
	if err != nil {
		return nil, err
	}
	moved, err := movedRkeys(ctx, m.reader.ID, collection)
	if err != nil {
		return nil, err
	}
	inSpace := rkeysOf(space)
	for _, record := range public {
		if rkey := syntax.RecordKey(atprepo.RkeyFromATURI(record.URI)); !inSpace[rkey] && !moved[rkey] {
			space = append(space, record)
		}
	}
	return space, nil
}

func (m movingRepo) ApplyWrites(ctx context.Context, sess *atsession.Session, writes []atprepo.RecordWrite) ([]*atprepo.RecordRef, error) {
	if !slices.ContainsFunc(writes, func(write atprepo.RecordWrite) bool { return keptPrivate(write.Collection) }) {
		return m.SessionWriter.ApplyWrites(ctx, sess, writes)
	}
	unlock, err := lockMove(ctx, m.reader)
	if err != nil {
		return nil, err
	}
	defer unlock()
	located := slices.Clone(writes)
	inSpace, public := 0, 0
	var publicDeletes []int
	for i, write := range writes {
		switch {
		case !keptPrivate(write.Collection):
			public++
			continue
		case write.Update || write.Delete:
			found, err := m.inSpace(ctx, sess, write.Collection, write.Rkey)
			if err != nil {
				return nil, err
			}
			if !found && write.Delete {
				publicDeletes = append(publicDeletes, i)
				continue
			}
			if !found {
				located[i].Update = false
			}
		}
		inSpace++
	}
	switch {
	case inSpace == 0:
		return m.SessionWriter.ApplyWrites(ctx, sess, located)
	case public > 0:
		return nil, atprepo.ErrSplitWrite
	}
	spaceWrites := slices.Clone(located)
	var publicOnly []atprepo.RecordWrite
	for _, i := range slices.Backward(publicDeletes) {
		publicOnly = append(publicOnly, located[i])
		spaceWrites = slices.Delete(spaceWrites, i, i+1)
	}
	leaving := slices.DeleteFunc(slices.Clone(spaceWrites), func(write atprepo.RecordWrite) bool { return !write.Delete })
	if err := rememberMoved(ctx, m.reader.ID, leaving); err != nil {
		return nil, err
	}
	refs, err := m.Space.ApplyWrites(ctx, sess, spaceWrites)
	if err != nil {
		return nil, err
	}
	if err := rememberMoved(ctx, m.reader.ID, publicOnly); err != nil {
		repair(ctx, m.reader, "public delete during the move", err)
	}
	for _, i := range publicDeletes {
		refs = slices.Insert(refs, min(i, len(refs)), nil)
	}
	return refs, nil
}

func (m movingRepo) PutRecordIfCID(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey string, record map[string]any, cid string) (*atprepo.RecordRef, error) {
	if !keptPrivate(collection) {
		return m.Private.PutRecordIfCID(ctx, sess, collection, rkey, record, cid)
	}
	unlock, err := lockMove(ctx, m.reader)
	if err != nil {
		return nil, err
	}
	defer unlock()
	current, err := m.GetRecord(ctx, sess, collection, syntax.RecordKey(rkey))
	if atprepo.IsAPIError(err, "RecordNotFound") || (err == nil && current.CID != cid) {
		return nil, atprepo.ErrInvalidSwap
	}
	if err != nil {
		return nil, err
	}
	return m.Space.PutRecord(ctx, sess, collection, rkey, record)
}

func (m movingRepo) GetLatestCommit(ctx context.Context, sess *atsession.Session, collection syntax.NSID) (string, error) {
	if !keptPrivate(collection) {
		return m.Private.GetLatestCommit(ctx, sess, collection)
	}
	space, err := m.Space.GetLatestCommit(ctx, sess)
	if err != nil {
		return "", err
	}
	public, err := m.SessionWriter.GetLatestCommit(ctx, sess, collection)
	if err != nil {
		return "", err
	}
	return space + " " + public, nil
}

func (m movingRepo) unchangedSince(ctx context.Context, sess *atsession.Session, collection syntax.NSID, commit string) error {
	head, err := m.GetLatestCommit(ctx, sess, collection)
	if err != nil {
		return err
	}
	if head != commit {
		return atprepo.ErrInvalidSwap
	}
	return nil
}

func (m movingRepo) CreateRecordIfCommit(ctx context.Context, sess *atsession.Session, collection syntax.NSID, record map[string]any, commit string) (*atprepo.RecordRef, error) {
	if !keptPrivate(collection) {
		return m.Private.CreateRecordIfCommit(ctx, sess, collection, record, commit)
	}
	if err := m.unchangedSince(ctx, sess, collection, commit); err != nil {
		return nil, err
	}
	return m.Space.CreateRecord(ctx, sess, collection, record)
}

func (m movingRepo) ApplyWritesIfCommit(ctx context.Context, sess *atsession.Session, writes []atprepo.RecordWrite, commit string) ([]*atprepo.RecordRef, error) {
	if !slices.ContainsFunc(writes, func(write atprepo.RecordWrite) bool { return keptPrivate(write.Collection) }) {
		return m.Private.ApplyWritesIfCommit(ctx, sess, writes, commit)
	}
	if err := m.unchangedSince(ctx, sess, writes[0].Collection, commit); err != nil {
		return nil, err
	}
	return m.ApplyWrites(ctx, sess, writes)
}
