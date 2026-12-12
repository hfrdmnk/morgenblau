package atprepo

import (
	"context"
	"fmt"

	"app/atsession"
	"github.com/bluesky-social/indigo/atproto/syntax"
)

func (SessionWriter) GetLatestCommit(ctx context.Context, sess *atsession.Session, _ syntax.NSID) (string, error) {
	var out struct {
		CID string `json:"cid"`
	}
	err := sess.APIClient().Get(ctx, syntax.NSID("com.atproto.sync.getLatestCommit"), map[string]any{"did": sess.Data.AccountDID.String()}, &out)
	if err != nil {
		return "", err
	}
	if out.CID == "" {
		return "", fmt.Errorf("PDS returned an empty repository head")
	}
	return out.CID, nil
}

func (SessionWriter) CreateRecordIfCommit(ctx context.Context, sess *atsession.Session, collection syntax.NSID, record map[string]any, commit string) (*RecordRef, error) {
	if commit == "" {
		return nil, fmt.Errorf("conditional create requires a repository head")
	}
	body := struct {
		createRecordBody
		SwapCommit string `json:"swapCommit"`
	}{createRecordBody{Repo: sess.Data.AccountDID.String(), Collection: collection.String(), Record: record}, commit}
	var out RecordRef
	if err := sess.APIClient().Post(ctx, syntax.NSID("com.atproto.repo.createRecord"), body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (SessionWriter) PutRecordIfCID(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey string, record map[string]any, cid string) (*RecordRef, error) {
	if cid == "" {
		return nil, fmt.Errorf("conditional update requires a record CID")
	}
	body := struct {
		putRecordBody
		SwapRecord string `json:"swapRecord"`
	}{putRecordBody{Repo: sess.Data.AccountDID.String(), Collection: collection.String(), Rkey: rkey, Record: record}, cid}
	var out RecordRef
	if err := sess.APIClient().Post(ctx, syntax.NSID("com.atproto.repo.putRecord"), body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (w SessionWriter) ApplyWritesIfCommit(ctx context.Context, sess *atsession.Session, writes []RecordWrite, commit string) ([]*RecordRef, error) {
	if commit == "" {
		return nil, fmt.Errorf("conditional applyWrites requires a repository head")
	}
	return w.applyWrites(ctx, sess, writes, commit)
}
