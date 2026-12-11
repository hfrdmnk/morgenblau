package atprepo

import (
	"context"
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
