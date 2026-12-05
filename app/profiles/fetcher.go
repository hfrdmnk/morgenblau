package profiles

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/bluesky-social/indigo/atproto/atclient"
	"github.com/bluesky-social/indigo/atproto/syntax"

	"app/atxrpc"
)

type PDSFetcher struct {
	Client   *http.Client
	Cooldown *atxrpc.HostCooldown
}

type getRecordResp struct {
	URI   string         `json:"uri"`
	CID   string         `json:"cid"`
	Value map[string]any `json:"value"`
}

func (f PDSFetcher) FetchProfile(ctx context.Context, did syntax.DID, pdsEndpoint string) (ProfileRecord, error) {
	if pdsEndpoint == "" {
		return ProfileRecord{}, errors.New("empty PDS endpoint")
	}
	client := atxrpc.New(pdsEndpoint, f.Client, f.Cooldown)
	var out getRecordResp
	params := map[string]any{
		"repo":       did.String(),
		"collection": "app.bsky.actor.profile",
		"rkey":       "self",
	}
	err := client.Get(ctx, syntax.NSID("com.atproto.repo.getRecord"), params, &out)
	if isRecordNotFound(err) {
		return ProfileRecord{}, nil
	}
	if err != nil {
		return ProfileRecord{}, err
	}

	var record ProfileRecord
	if v, ok := out.Value["displayName"].(string); ok && v != "" {
		s := v
		record.DisplayName = &s
	}
	if v, ok := out.Value["description"].(string); ok && v != "" {
		s := v
		record.Description = &s
	}
	if blob, ok := out.Value["avatar"].(map[string]any); ok {
		if ref, ok := blob["ref"].(map[string]any); ok {
			if link, ok := ref["$link"].(string); ok && link != "" {
				u := buildBlobURL(pdsEndpoint, did, link)
				record.Avatar = &u
			}
		}
	}
	return record, nil
}

func isRecordNotFound(err error) bool {
	var apiErr *atclient.APIError
	return errors.As(err, &apiErr) && apiErr.Name == "RecordNotFound"
}

func buildBlobURL(pdsEndpoint string, did syntax.DID, cid string) string {
	u, err := url.Parse(pdsEndpoint)
	if err != nil {
		return ""
	}
	u.Path = "/xrpc/com.atproto.sync.getBlob"
	q := u.Query()
	q.Set("did", did.String())
	q.Set("cid", cid)
	u.RawQuery = q.Encode()
	return u.String()
}
