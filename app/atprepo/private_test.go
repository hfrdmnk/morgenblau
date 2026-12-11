package atprepo

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bluesky-social/indigo/atproto/syntax"
)

func TestAPrivateBatchNeverMixesSpaceAndPublicRecords(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++ }))
	defer srv.Close()
	private := Private{Space: SpaceWriter{Type: "blue.morgen.personal", Skey: "self"}, Collections: []syntax.NSID{"blue.morgen.feed.subscription"}}

	_, err := private.ApplyWrites(context.Background(), newTestSession(t, srv), []RecordWrite{
		{Collection: "site.standard.graph.subscription", Rkey: "3la", Record: map[string]any{}},
		{Collection: "blue.morgen.feed.subscription", Rkey: "3lb", Record: map[string]any{}},
	})

	if !errors.Is(err, ErrSplitWrite) || calls != 0 {
		t.Errorf("err = %v after %d requests, want ErrSplitWrite before any request", err, calls)
	}
}

func TestAPrivateConditionalWriteToAPublicCollectionIsCheckedAgainstThePublicHead(t *testing.T) {
	var swapped []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/xrpc/com.atproto.sync.getLatestCommit":
			_, _ = w.Write([]byte(`{"cid":"public-head"}`))
		case "/xrpc/com.atproto.space.getLatestCommit":
			_, _ = w.Write([]byte(`{"commit":{"rev":"space-rev"}}`))
		case "/xrpc/com.atproto.repo.createRecord":
			var body struct {
				SwapCommit string `json:"swapCommit"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			swapped = append(swapped, body.SwapCommit)
			_, _ = w.Write([]byte(`{"uri":"at://did:plc:example/site.standard.graph.subscription/3la","cid":"new-cid"}`))
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(http.StatusNotImplemented)
		}
	}))
	defer srv.Close()
	sess := newTestSession(t, srv)
	ctx := context.Background()
	private := Private{Space: SpaceWriter{Type: "blue.morgen.personal", Skey: "self"}, Collections: []syntax.NSID{"blue.morgen.feed.subscription"}}
	public := syntax.NSID("site.standard.graph.subscription")

	head, err := private.GetLatestCommit(ctx, sess, public)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := private.CreateRecordIfCommit(ctx, sess, public, map[string]any{}, head); err != nil {
		t.Fatal(err)
	}
	if spaceHead, _ := private.GetLatestCommit(ctx, sess, "blue.morgen.feed.subscription"); spaceHead != "space-rev" {
		t.Errorf("space head = %q, want the space revision for a private collection", spaceHead)
	}
	if len(swapped) != 1 || swapped[0] != "public-head" {
		t.Errorf("public createRecord swapped on %v, want the public repository head", swapped)
	}
}
