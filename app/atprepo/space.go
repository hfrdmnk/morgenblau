package atprepo

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/bluesky-social/indigo/atproto/atclient"
	"github.com/bluesky-social/indigo/atproto/syntax"

	"app/atsession"
)

const spaceURIPrefix = "at:space/"

const personalSpacePolicy = "com.atproto.personalspace.policy"

type SpaceWriter struct {
	Type syntax.NSID
	Skey string
}

func (w SpaceWriter) URI(sess *atsession.Session) string {
	return spaceURIPrefix + sess.Data.AccountDID.String() + "/" + w.Type.String() + "/" + w.Skey
}

type SpaceSupport int

const (
	SpaceUnsupported SpaceSupport = iota
	SpaceMissing
	SpaceExists
)

func (w SpaceWriter) Probe(ctx context.Context, sess *atsession.Session) (SpaceSupport, error) {
	err := sess.APIClient().Get(ctx, syntax.NSID("com.atproto.space.getSpace"), map[string]any{"space": w.URI(sess)}, nil)
	switch {
	case err == nil:
		return SpaceExists, nil
	case IsAPIError(err, "SpaceNotFound"):
		return SpaceMissing, nil
	case spacesUnavailable(err):
		return SpaceUnsupported, nil
	}
	return SpaceUnsupported, err
}

func spacesUnavailable(err error) bool {
	return HostLacksSpaces(err) || SpaceAccessMissing(err) || IsAPIError(err, "InvalidToken")
}

func HostLacksSpaces(err error) bool {
	var apiErr *atclient.APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	switch {
	case apiErr.Name == "MethodNotImplemented", apiErr.Name == "MethodNotFound":
		return true
	case apiErr.Name == "InvalidRequest" && strings.HasPrefix(apiErr.Message, "No service configured"):
		return true
	case apiErr.Name == "ScopeMissingError" && strings.HasPrefix(apiErr.Message, `Missing required scope "rpc:`):
		return true
	}
	return apiErr.StatusCode == http.StatusNotFound || apiErr.StatusCode == http.StatusNotImplemented
}

func SpaceAccessMissing(err error) bool {
	var apiErr *atclient.APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	switch apiErr.Name {
	case "ScopeMissingError", "InsufficientScope", "NotAuthorized":
		return true
	}
	return apiErr.StatusCode == http.StatusForbidden
}

func (w SpaceWriter) CreateSpace(ctx context.Context, sess *atsession.Session) error {
	body := map[string]any{
		"spaceType": w.Type.String(),
		"skey":      w.Skey,
		"policy":    map[string]any{"$type": personalSpacePolicy},
	}
	err := sess.APIClient().Post(ctx, syntax.NSID("com.atproto.space.createSpace"), body, nil)
	if IsAPIError(err, "SpaceAlreadyExists") {
		return nil
	}
	return err
}

func (w SpaceWriter) recordURI(sess *atsession.Session, collection, rkey string) string {
	return w.URI(sess) + "/" + sess.Data.AccountDID.String() + "/" + collection + "/" + rkey
}

type spaceRecordBody struct {
	Space      string         `json:"space"`
	Repo       string         `json:"repo"`
	Collection string         `json:"collection"`
	Rkey       string         `json:"rkey,omitempty"`
	Record     map[string]any `json:"record,omitempty"`
}

func (w SpaceWriter) CreateRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, record map[string]any) (*RecordRef, error) {
	return w.post(ctx, sess, "com.atproto.space.createRecord", spaceRecordBody{Space: w.URI(sess), Repo: sess.Data.AccountDID.String(), Collection: collection.String(), Record: record})
}

func (w SpaceWriter) PutRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey string, record map[string]any) (*RecordRef, error) {
	return w.post(ctx, sess, "com.atproto.space.putRecord", spaceRecordBody{Space: w.URI(sess), Repo: sess.Data.AccountDID.String(), Collection: collection.String(), Rkey: rkey, Record: record})
}

func (w SpaceWriter) post(ctx context.Context, sess *atsession.Session, method string, body spaceRecordBody) (*RecordRef, error) {
	var out RecordRef
	if err := sess.APIClient().Post(ctx, syntax.NSID(method), body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (w SpaceWriter) DeleteRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey string) error {
	body := spaceRecordBody{Space: w.URI(sess), Repo: sess.Data.AccountDID.String(), Collection: collection.String(), Rkey: rkey}
	return sess.APIClient().Post(ctx, syntax.NSID("com.atproto.space.deleteRecord"), body, nil)
}

func (w SpaceWriter) ApplyWrites(ctx context.Context, sess *atsession.Session, writes []RecordWrite) ([]*RecordRef, error) {
	if len(writes) == 0 {
		return nil, fmt.Errorf("applyWrites requires at least one write")
	}
	body := struct {
		Space  string              `json:"space"`
		Repo   string              `json:"repo"`
		Writes []applyWritesOpBody `json:"writes"`
	}{Space: w.URI(sess), Repo: sess.Data.AccountDID.String(), Writes: make([]applyWritesOpBody, 0, len(writes))}
	for _, write := range writes {
		rkey, err := syntax.ParseRecordKey(write.Rkey.String())
		if err != nil {
			return nil, fmt.Errorf("invalid applyWrites rkey: %w", err)
		}
		op := applyWritesOpBody{Type: "com.atproto.space.applyWrites#create", Collection: write.Collection.String(), Rkey: rkey.String(), Value: write.Record}
		switch {
		case write.Delete:
			op.Type, op.Value = "com.atproto.space.applyWrites#delete", nil
		case write.Update:
			op.Type = "com.atproto.space.applyWrites#update"
		}
		body.Writes = append(body.Writes, op)
	}
	var response applyWritesResponse
	if err := sess.APIClient().Post(ctx, syntax.NSID("com.atproto.space.applyWrites"), body, &response); err != nil {
		return nil, err
	}
	refs := make([]*RecordRef, len(writes))
	for i, write := range writes {
		refs[i] = &RecordRef{URI: w.recordURI(sess, write.Collection.String(), write.Rkey.String())}
		if i < len(response.Results) && !write.Delete && response.Results[i].URI == refs[i].URI {
			refs[i].CID = response.Results[i].CID
		}
	}
	return refs, nil
}

func (w SpaceWriter) GetRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey syntax.RecordKey) (*ListedRecord, error) {
	params := map[string]any{"space": w.URI(sess), "repo": sess.Data.AccountDID.String(), "collection": collection.String(), "rkey": rkey.String()}
	var out ListedRecord
	if err := sess.APIClient().Get(ctx, syntax.NSID("com.atproto.space.getRecord"), params, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

type spaceListedRecord struct {
	Collection string         `json:"collection"`
	Rkey       string         `json:"rkey"`
	CID        string         `json:"cid"`
	Value      map[string]any `json:"value"`
}

func (w SpaceWriter) ListRecords(ctx context.Context, sess *atsession.Session, collection syntax.NSID) ([]ListedRecord, error) {
	var (
		out    []ListedRecord
		cursor string
	)
	for {
		params := map[string]any{"space": w.URI(sess), "repo": sess.Data.AccountDID.String(), "collection": collection.String(), "limit": 100}
		if cursor != "" {
			params["cursor"] = cursor
		}
		var resp struct {
			Records []spaceListedRecord `json:"records"`
			Cursor  string              `json:"cursor"`
		}
		if err := sess.APIClient().Get(ctx, syntax.NSID("com.atproto.space.listRecords"), params, &resp); err != nil {
			return nil, err
		}
		for _, r := range resp.Records {
			out = append(out, ListedRecord{URI: w.recordURI(sess, r.Collection, r.Rkey), CID: r.CID, Value: r.Value})
		}
		if resp.Cursor == "" {
			return out, nil
		}
		cursor = resp.Cursor
	}
}

func (w SpaceWriter) GetLatestCommit(ctx context.Context, sess *atsession.Session) (string, error) {
	var out struct {
		Commit struct {
			Rev string `json:"rev"`
		} `json:"commit"`
	}
	err := sess.APIClient().Get(ctx, syntax.NSID("com.atproto.space.getLatestCommit"), map[string]any{"space": w.URI(sess), "repo": sess.Data.AccountDID.String()}, &out)
	if IsAPIError(err, "RepoNotFound") {
		return emptySpaceRepo, nil
	}
	if err != nil {
		return "", err
	}
	if out.Commit.Rev == "" {
		return "", fmt.Errorf("PDS returned an empty space revision")
	}
	return out.Commit.Rev, nil
}

const emptySpaceRepo = "empty"

func IsAPIError(err error, name string) bool {
	var apiErr *atclient.APIError
	return errors.As(err, &apiErr) && apiErr.Name == name
}
