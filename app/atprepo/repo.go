package atprepo

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"app/atsession"
	"github.com/bluesky-social/indigo/atproto/syntax"
)

func RkeyFromATURI(uri string) string {
	if rest, ok := strings.CutPrefix(uri, spaceURIPrefix); ok {
		parts := strings.Split(rest, "/")
		if len(parts) != 6 || slices.Contains(parts, "") {
			return ""
		}
		return parts[5]
	}
	parts := strings.Split(uri, "/")
	if len(parts) != 5 || parts[0] != "at:" || parts[1] != "" || parts[2] == "" || parts[3] == "" || parts[4] == "" {
		return ""
	}
	return parts[4]
}

type RecordRef struct {
	URI string `json:"uri"`
	CID string `json:"cid"`
}

type RecordWrite struct {
	Collection syntax.NSID
	Rkey       syntax.RecordKey
	Record     map[string]any
	Update     bool
	Delete     bool
}

type Writer interface {
	CreateRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, record map[string]any) (*RecordRef, error)
	PutRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey string, record map[string]any) (*RecordRef, error)
	DeleteRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey string) error
}

type AtomicWriter interface {
	ApplyWrites(ctx context.Context, sess *atsession.Session, writes []RecordWrite) ([]*RecordRef, error)
}

type RecordGetter interface {
	GetRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey syntax.RecordKey) (*ListedRecord, error)
}

type ListedRecord struct {
	URI   string         `json:"uri"`
	CID   string         `json:"cid"`
	Value map[string]any `json:"value"`
}

type Lister interface {
	ListRecords(ctx context.Context, sess *atsession.Session, collection syntax.NSID) ([]ListedRecord, error)
}

type SessionWriter struct{}

type createRecordBody struct {
	Repo       string         `json:"repo"`
	Collection string         `json:"collection"`
	Record     map[string]any `json:"record"`
}

type putRecordBody struct {
	Repo       string         `json:"repo"`
	Collection string         `json:"collection"`
	Rkey       string         `json:"rkey"`
	Record     map[string]any `json:"record"`
}

type deleteRecordBody struct {
	Repo       string `json:"repo"`
	Collection string `json:"collection"`
	Rkey       string `json:"rkey"`
}

type applyWritesBody struct {
	Repo       string              `json:"repo"`
	Writes     []applyWritesOpBody `json:"writes"`
	SwapCommit string              `json:"swapCommit,omitempty"`
}

type applyWritesOpBody struct {
	Type       string         `json:"$type"`
	Collection string         `json:"collection"`
	Rkey       string         `json:"rkey,omitempty"`
	Value      map[string]any `json:"value,omitempty"`
}

type applyWritesResponse struct {
	Results []applyWritesResult `json:"results"`
}

type applyWritesResult struct {
	Type string `json:"$type"`
	URI  string `json:"uri"`
	CID  string `json:"cid"`
}

func (SessionWriter) CreateRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, record map[string]any) (*RecordRef, error) {
	body := createRecordBody{
		Repo:       sess.Data.AccountDID.String(),
		Collection: collection.String(),
		Record:     record,
	}
	var out RecordRef
	if err := sess.APIClient().Post(ctx, syntax.NSID("com.atproto.repo.createRecord"), body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (w SessionWriter) ApplyWrites(ctx context.Context, sess *atsession.Session, writes []RecordWrite) ([]*RecordRef, error) {
	return w.applyWrites(ctx, sess, writes, "")
}

func (SessionWriter) applyWrites(ctx context.Context, sess *atsession.Session, writes []RecordWrite, swapCommit string) ([]*RecordRef, error) {
	if len(writes) == 0 {
		return nil, fmt.Errorf("applyWrites requires at least one write")
	}
	body := applyWritesBody{
		Repo:       sess.Data.AccountDID.String(),
		Writes:     make([]applyWritesOpBody, 0, len(writes)),
		SwapCommit: swapCommit,
	}
	for _, write := range writes {
		rkey, err := syntax.ParseRecordKey(write.Rkey.String())
		if err != nil {
			return nil, fmt.Errorf("invalid applyWrites rkey: %w", err)
		}
		op := applyWritesOpBody{
			Type:       "com.atproto.repo.applyWrites#create",
			Collection: write.Collection.String(),
			Rkey:       rkey.String(),
			Value:      write.Record,
		}
		switch {
		case write.Delete:
			op.Type, op.Value = "com.atproto.repo.applyWrites#delete", nil
		case write.Update:
			op.Type = "com.atproto.repo.applyWrites#update"
		}
		body.Writes = append(body.Writes, op)
	}

	var response applyWritesResponse
	if err := sess.APIClient().Post(ctx, syntax.NSID("com.atproto.repo.applyWrites"), body, &response); err != nil {
		return nil, err
	}
	refs := make([]*RecordRef, len(writes))
	for i, write := range writes {
		refs[i] = &RecordRef{URI: "at://" + sess.Data.AccountDID.String() + "/" + write.Collection.String() + "/" + write.Rkey.String()}
	}
	if len(response.Results) != len(writes) {
		return refs, nil
	}
	for i, result := range response.Results {
		if (result.Type == "com.atproto.repo.applyWrites#createResult" || result.Type == "com.atproto.repo.applyWrites#updateResult") && result.URI == refs[i].URI && result.CID != "" {
			refs[i].CID = result.CID
		}
	}
	return refs, nil
}

func (SessionWriter) GetRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey syntax.RecordKey) (*ListedRecord, error) {
	params := map[string]any{
		"repo":       sess.Data.AccountDID.String(),
		"collection": collection.String(),
		"rkey":       rkey.String(),
	}
	var out ListedRecord
	if err := sess.APIClient().Get(ctx, syntax.NSID("com.atproto.repo.getRecord"), params, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (SessionWriter) PutRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey string, record map[string]any) (*RecordRef, error) {
	body := putRecordBody{
		Repo:       sess.Data.AccountDID.String(),
		Collection: collection.String(),
		Rkey:       rkey,
		Record:     record,
	}
	var out RecordRef
	if err := sess.APIClient().Post(ctx, syntax.NSID("com.atproto.repo.putRecord"), body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

type listRecordsResponse struct {
	Records []ListedRecord `json:"records"`
	Cursor  string         `json:"cursor"`
}

func (SessionWriter) ListRecords(ctx context.Context, sess *atsession.Session, collection syntax.NSID) ([]ListedRecord, error) {
	var (
		out    []ListedRecord
		cursor string
	)
	for {
		params := map[string]any{
			"repo":       sess.Data.AccountDID.String(),
			"collection": collection.String(),
			"limit":      100,
		}
		if cursor != "" {
			params["cursor"] = cursor
		}
		var resp listRecordsResponse
		if err := sess.APIClient().Get(ctx, syntax.NSID("com.atproto.repo.listRecords"), params, &resp); err != nil {
			return nil, err
		}
		out = append(out, resp.Records...)
		if resp.Cursor == "" {
			return out, nil
		}
		cursor = resp.Cursor
	}
}

func (SessionWriter) HasRecords(ctx context.Context, sess *atsession.Session, collection syntax.NSID) (bool, error) {
	params := map[string]any{"repo": sess.Data.AccountDID.String(), "collection": collection.String(), "limit": 1}
	var resp listRecordsResponse
	if err := sess.APIClient().Get(ctx, syntax.NSID("com.atproto.repo.listRecords"), params, &resp); err != nil {
		return false, err
	}
	return len(resp.Records) > 0, nil
}

func (SessionWriter) DeleteRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey string) error {
	body := deleteRecordBody{
		Repo:       sess.Data.AccountDID.String(),
		Collection: collection.String(),
		Rkey:       rkey,
	}
	return sess.APIClient().Post(ctx, syntax.NSID("com.atproto.repo.deleteRecord"), body, nil)
}
