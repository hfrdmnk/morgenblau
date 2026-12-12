package atprepo

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bluesky-social/indigo/atproto/atcrypto"
	"github.com/bluesky-social/indigo/atproto/auth/oauth"
	"github.com/bluesky-social/indigo/atproto/syntax"

	"app/atsession"
)

func newTestSession(t *testing.T, srv *httptest.Server) *atsession.Session {
	t.Helper()
	did, err := syntax.ParseDID("did:plc:example")
	if err != nil {
		t.Fatal(err)
	}
	priv, err := atcrypto.GeneratePrivateKeyP256()
	if err != nil {
		t.Fatal(err)
	}
	return atsession.WrapOAuth(&oauth.ClientSession{
		Client: srv.Client(),
		Config: &oauth.ClientConfig{},
		Data: &oauth.ClientSessionData{
			AccountDID:                   did,
			SessionID:                    "sid-1",
			HostURL:                      srv.URL,
			AuthServerTokenEndpoint:      srv.URL + "/oauth/token",
			AccessToken:                  "access-token",
			RefreshToken:                 "refresh-token",
			DPoPPrivateKeyMultibase:      priv.Multibase(),
			DPoPAuthServerNonce:          "auth-nonce",
			DPoPHostNonce:                "host-nonce",
			AuthServerURL:                srv.URL,
			AuthServerRevocationEndpoint: srv.URL + "/oauth/revoke",
		},
		DPoPPrivateKey: priv,
	})
}

func TestRkeyFromATURI(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{in: "at://did:plc:example/blue.morgen.feed.subscription/3la", want: "3la"},
		{in: "not-an-at-uri", want: ""},
		{in: "at://did:plc:example/blue.morgen.feed.subscription/", want: ""},
		{in: "at:space/did:plc:example/blue.morgen.personal/self/did:plc:example/blue.morgen.feed.save/3lb", want: "3lb"},
		{in: "at:space/did:plc:example/blue.morgen.personal/self", want: ""},
	}

	for _, tt := range cases {
		t.Run(tt.in, func(t *testing.T) {
			if got := RkeyFromATURI(tt.in); got != tt.want {
				t.Errorf("RkeyFromATURI(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestConditionalRecordWrites(t *testing.T) {
	pds, ok := any(SessionWriter{}).(interface {
		CreateRecordIfCommit(context.Context, *atsession.Session, syntax.NSID, map[string]any, string) (*RecordRef, error)
		PutRecordIfCID(context.Context, *atsession.Session, syntax.NSID, string, map[string]any, string) (*RecordRef, error)
		GetLatestCommit(context.Context, *atsession.Session, syntax.NSID) (string, error)
		ApplyWritesIfCommit(context.Context, *atsession.Session, []RecordWrite, string) ([]*RecordRef, error)
	})
	if !ok {
		t.Fatal("SessionWriter lacks conditional writes")
	}
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/xrpc/com.atproto.sync.getLatestCommit" {
			if r.URL.Query().Get("did") != "did:plc:example" {
				t.Error("wrong repo head DID")
			}
			_, _ = w.Write([]byte(`{"cid":"head-cid","rev":"3la"}`))
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		bodies = append(bodies, body)
		_ = json.NewEncoder(w).Encode(RecordRef{URI: "at://did:plc:example/blue.morgen.feed.subscription/3la", CID: "new-cid"})
	}))
	defer srv.Close()
	sess := newTestSession(t, srv)
	ctx := context.Background()
	head, err := pds.GetLatestCommit(ctx, sess, "blue.morgen.feed.subscription")
	if err != nil || head != "head-cid" {
		t.Fatalf("head=%q err=%v", head, err)
	}
	collection := syntax.NSID("blue.morgen.feed.subscription")
	if _, err := pds.CreateRecordIfCommit(ctx, sess, collection, map[string]any{"title": "Example"}, head); err != nil {
		t.Fatal(err)
	}
	if _, err := pds.PutRecordIfCID(ctx, sess, collection, "3la", map[string]any{"title": "Updated"}, "old-cid"); err != nil {
		t.Fatal(err)
	}
	if _, err := pds.ApplyWritesIfCommit(ctx, sess, []RecordWrite{{Collection: collection, Rkey: "3la", Record: map[string]any{"title": "Upgraded"}, Update: true}}, head); err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 3 || bodies[0]["swapCommit"] != "head-cid" || bodies[1]["swapRecord"] != "old-cid" || bodies[1]["rkey"] != "3la" || bodies[2]["swapCommit"] != "head-cid" {
		t.Fatalf("missing write preconditions: %+v", bodies)
	}
	if op := bodies[2]["writes"].([]any)[0].(map[string]any); op["$type"] != "com.atproto.repo.applyWrites#update" || op["rkey"] != "3la" {
		t.Fatalf("applyWrites op = %+v, want an update of 3la", op)
	}
	if _, err := pds.CreateRecordIfCommit(ctx, sess, collection, nil, ""); err == nil {
		t.Fatal("empty commit must not become an unconditional create")
	}
	if _, err := pds.PutRecordIfCID(ctx, sess, collection, "3la", nil, ""); err == nil {
		t.Fatal("empty CID must not become an unconditional update")
	}
	if _, err := pds.ApplyWritesIfCommit(ctx, sess, []RecordWrite{{Collection: collection, Rkey: "3la", Update: true}}, ""); err == nil {
		t.Fatal("empty commit must not become unconditional writes")
	}
}

func TestCreateRecord_PostsCorrectBody(t *testing.T) {
	var got map[string]any
	srv := repoServer(t, "com.atproto.repo.createRecord", func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(RecordRef{URI: "at://did:plc:example/blue.morgen.feed.subscription/3la", CID: "bafy"})
	})
	defer srv.Close()

	out, err := (SessionWriter{}).CreateRecord(context.Background(), newTestSession(t, srv), syntax.NSID("blue.morgen.feed.subscription"), map[string]any{
		"feedUrl": "https://example.com/feed.xml",
	})
	if err != nil {
		t.Fatalf("CreateRecord: %v", err)
	}
	if out.URI == "" || out.CID != "bafy" {
		t.Fatalf("ref = %+v", out)
	}
	assertRepoWriteBody(t, got, "did:plc:example", "blue.morgen.feed.subscription", "", "https://example.com/feed.xml")
}

func TestPutRecord_PostsCorrectBody(t *testing.T) {
	var got map[string]any
	srv := repoServer(t, "com.atproto.repo.putRecord", func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(RecordRef{URI: "at://did:plc:example/blue.morgen.feed.subscription/3la", CID: "bafy"})
	})
	defer srv.Close()

	_, err := (SessionWriter{}).PutRecord(context.Background(), newTestSession(t, srv), syntax.NSID("blue.morgen.feed.subscription"), "3la", map[string]any{
		"feedUrl": "https://example.com/feed.xml",
	})
	if err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
	assertRepoWriteBody(t, got, "did:plc:example", "blue.morgen.feed.subscription", "3la", "https://example.com/feed.xml")
}

func TestApplyWrites_PostsCreateOperationsAndReturnsRefs(t *testing.T) {
	var got map[string]any
	srv := repoServer(t, "com.atproto.repo.applyWrites", func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": []map[string]any{
				{"$type": "com.atproto.repo.applyWrites#createResult", "uri": "at://did:plc:example/site.standard.graph.subscription/3a", "cid": "bafy-a"},
				{"$type": "com.atproto.repo.applyWrites#createResult", "uri": "at://did:plc:example/blue.morgen.feed.subscription/3b", "cid": "bafy-b"},
			},
		})
	})
	defer srv.Close()

	refs, err := (SessionWriter{}).ApplyWrites(context.Background(), newTestSession(t, srv), []RecordWrite{
		{Collection: syntax.NSID("site.standard.graph.subscription"), Rkey: syntax.RecordKey("3a"), Record: map[string]any{"publication": "at://pub/example"}},
		{Collection: syntax.NSID("blue.morgen.feed.subscription"), Rkey: syntax.RecordKey("3b"), Record: map[string]any{"title": "Example"}},
	})
	if err != nil {
		t.Fatalf("ApplyWrites: %v", err)
	}
	if got["repo"] != "did:plc:example" {
		t.Errorf("repo = %v", got["repo"])
	}
	writes, ok := got["writes"].([]any)
	if !ok || len(writes) != 2 {
		t.Fatalf("writes = %#v, want two operations", got["writes"])
	}
	wantCollections := []string{"site.standard.graph.subscription", "blue.morgen.feed.subscription"}
	for i, value := range writes {
		write, ok := value.(map[string]any)
		if !ok {
			t.Fatalf("writes[%d] = %#v", i, value)
		}
		if write["$type"] != "com.atproto.repo.applyWrites#create" || write["collection"] != wantCollections[i] {
			t.Errorf("writes[%d] = %v", i, write)
		}
		if _, ok := write["value"].(map[string]any); !ok {
			t.Errorf("writes[%d].value = %T, want record object", i, write["value"])
		}
	}
	if len(refs) != 2 || refs[0].URI != "at://did:plc:example/site.standard.graph.subscription/3a" || refs[1].CID != "bafy-b" {
		t.Errorf("refs = %+v", refs)
	}
}

func TestApplyWrites_PostsDeleteOperationsWithoutValues(t *testing.T) {
	var got map[string]any
	srv := repoServer(t, "com.atproto.repo.applyWrites", func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{
			{"$type": "com.atproto.repo.applyWrites#deleteResult"},
			{"$type": "com.atproto.repo.applyWrites#deleteResult"},
		}})
	})
	defer srv.Close()

	refs, err := (SessionWriter{}).ApplyWrites(context.Background(), newTestSession(t, srv), []RecordWrite{
		{Collection: syntax.NSID("site.standard.graph.subscription"), Rkey: syntax.RecordKey("3a"), Delete: true},
		{Collection: syntax.NSID("blue.morgen.feed.subscription"), Rkey: syntax.RecordKey("3b"), Delete: true},
	})
	if err != nil {
		t.Fatalf("ApplyWrites: %v", err)
	}
	writes, ok := got["writes"].([]any)
	if !ok || len(writes) != 2 {
		t.Fatalf("writes = %#v, want two operations", got["writes"])
	}
	for i, want := range []string{"3a", "3b"} {
		write, ok := writes[i].(map[string]any)
		if !ok || write["$type"] != "com.atproto.repo.applyWrites#delete" || write["rkey"] != want {
			t.Errorf("writes[%d] = %v, want a delete of %q", i, writes[i], want)
		}
		if _, hasValue := write["value"]; hasValue {
			t.Errorf("writes[%d] carries a value; a delete must not", i)
		}
	}
	if len(refs) != 2 || refs[1].URI != "at://did:plc:example/blue.morgen.feed.subscription/3b" || refs[1].CID != "" {
		t.Errorf("refs = %+v, want URIs without CIDs for deletes", refs)
	}
}

func TestApplyWrites_SendsClientChosenRecordKeys(t *testing.T) {
	var got map[string]any
	srv := repoServer(t, "com.atproto.repo.applyWrites", func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{
			{"$type": "com.atproto.repo.applyWrites#createResult", "uri": "at://did:plc:example/site.standard.graph.subscription/3exist", "cid": "bafy-a"},
			{"$type": "com.atproto.repo.applyWrites#createResult", "uri": "at://did:plc:example/blue.morgen.feed.subscription/3side", "cid": "bafy-b"},
		}})
	})
	defer srv.Close()

	_, err := (SessionWriter{}).ApplyWrites(context.Background(), newTestSession(t, srv), []RecordWrite{
		{Collection: syntax.NSID("site.standard.graph.subscription"), Rkey: syntax.RecordKey("3exist"), Record: map[string]any{"publication": "at://pub/example"}},
		{Collection: syntax.NSID("blue.morgen.feed.subscription"), Rkey: syntax.RecordKey("3side"), Record: map[string]any{"title": "Example"}},
	})
	if err != nil {
		t.Fatalf("ApplyWrites: %v", err)
	}
	writes, ok := got["writes"].([]any)
	if !ok || len(writes) != 2 {
		t.Fatalf("writes = %#v, want two operations", got["writes"])
	}
	for i, want := range []string{"3exist", "3side"} {
		write, ok := writes[i].(map[string]any)
		if !ok || write["rkey"] != want {
			t.Errorf("writes[%d] = %v, want rkey %q", i, writes[i], want)
		}
	}
}

func TestApplyWrites_MissingResultsUsesClientChosenRecordKeys(t *testing.T) {
	srv := repoServer(t, "com.atproto.repo.applyWrites", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"commit": map[string]any{"cid": "bafy-commit", "rev": "3rev"}})
	})
	defer srv.Close()

	refs, err := (SessionWriter{}).ApplyWrites(context.Background(), newTestSession(t, srv), []RecordWrite{
		{Collection: syntax.NSID("site.standard.graph.subscription"), Rkey: syntax.RecordKey("3exist"), Record: map[string]any{"publication": "at://pub/example"}},
		{Collection: syntax.NSID("blue.morgen.feed.subscription"), Rkey: syntax.RecordKey("3side"), Record: map[string]any{"title": "Example"}},
	})
	if err != nil {
		t.Fatalf("ApplyWrites: %v", err)
	}
	if len(refs) != 2 {
		t.Fatalf("refs = %+v, want two synthetic record refs", refs)
	}
	if refs[0].URI != "at://did:plc:example/site.standard.graph.subscription/3exist" || refs[1].URI != "at://did:plc:example/blue.morgen.feed.subscription/3side" {
		t.Errorf("refs = %+v", refs)
	}
	if refs[0].CID != "" || refs[1].CID != "" {
		t.Errorf("CIDs = %q, %q, want empty when applyWrites omits results", refs[0].CID, refs[1].CID)
	}
}

func TestApplyWrites_PropagatesUpstreamError(t *testing.T) {
	srv := repoServer(t, "com.atproto.repo.applyWrites", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"InvalidRequest","message":"bad writes"}`))
	})
	defer srv.Close()

	_, err := (SessionWriter{}).ApplyWrites(context.Background(), newTestSession(t, srv), []RecordWrite{
		{Collection: syntax.NSID("site.standard.graph.subscription"), Rkey: syntax.RecordKey("3err"), Record: map[string]any{"publication": "at://pub/example"}},
	})
	if err == nil {
		t.Fatal("expected upstream error")
	}
	if !strings.Contains(err.Error(), "400") && !strings.Contains(err.Error(), "bad writes") {
		t.Fatalf("error = %v, want status detail", err)
	}
}

func TestApplyWrites_UsesClientChosenKeysForIncompleteResults(t *testing.T) {
	srv := repoServer(t, "com.atproto.repo.applyWrites", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{
			{"$type": "com.atproto.repo.applyWrites#createResult", "uri": "at://did:plc:example/site.standard.graph.subscription/3a", "cid": "bafy-a"},
		}})
	})
	defer srv.Close()

	_, err := (SessionWriter{}).ApplyWrites(context.Background(), newTestSession(t, srv), []RecordWrite{
		{Collection: syntax.NSID("site.standard.graph.subscription"), Rkey: syntax.RecordKey("3a"), Record: map[string]any{"publication": "at://pub/example"}},
		{Collection: syntax.NSID("blue.morgen.feed.subscription"), Rkey: syntax.RecordKey("3b"), Record: map[string]any{"title": "Example"}},
	})
	if err != nil {
		t.Fatalf("ApplyWrites: %v", err)
	}
}

func TestGetRecord_ReadsOneRecord(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/xrpc/com.atproto.repo.getRecord" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		for key, want := range map[string]string{"repo": "did:plc:example", "collection": "blue.morgen.feed.subscription", "rkey": "3side"} {
			if got := r.URL.Query().Get(key); got != want {
				t.Errorf("query %s = %q, want %q", key, got, want)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"uri":   "at://did:plc:example/blue.morgen.feed.subscription/3side",
			"cid":   "bafy-side",
			"value": map[string]any{"title": "Example"},
		})
	}))
	defer srv.Close()

	record, err := (SessionWriter{}).GetRecord(context.Background(), newTestSession(t, srv), syntax.NSID("blue.morgen.feed.subscription"), syntax.RecordKey("3side"))
	if err != nil {
		t.Fatalf("GetRecord: %v", err)
	}
	if record.URI != "at://did:plc:example/blue.morgen.feed.subscription/3side" || record.CID != "bafy-side" || record.Value["title"] != "Example" {
		t.Errorf("record = %+v", record)
	}
}

func TestDeleteRecord_PostsCorrectBody(t *testing.T) {
	var got map[string]any
	srv := repoServer(t, "com.atproto.repo.deleteRecord", func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{})
	})
	defer srv.Close()

	if err := (SessionWriter{}).DeleteRecord(context.Background(), newTestSession(t, srv), syntax.NSID("blue.morgen.feed.subscription"), "3la"); err != nil {
		t.Fatalf("DeleteRecord: %v", err)
	}
	if got["repo"] != "did:plc:example" {
		t.Errorf("repo = %v", got["repo"])
	}
	if got["collection"] != "blue.morgen.feed.subscription" {
		t.Errorf("collection = %v", got["collection"])
	}
	if got["rkey"] != "3la" {
		t.Errorf("rkey = %v", got["rkey"])
	}
}

func TestCreateRecord_PropagatesUpstreamError(t *testing.T) {
	srv := repoServer(t, "com.atproto.repo.createRecord", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"InvalidRequest","message":"bad record"}`))
	})
	defer srv.Close()

	_, err := (SessionWriter{}).CreateRecord(context.Background(), newTestSession(t, srv), syntax.NSID("blue.morgen.feed.subscription"), map[string]any{
		"feedUrl": "https://example.com/feed.xml",
	})
	if err == nil {
		t.Fatal("expected upstream error")
	}
	if !strings.Contains(err.Error(), "400") && !strings.Contains(err.Error(), "bad record") {
		t.Fatalf("error = %v, want status detail", err)
	}
}

func TestListRecords_PagesUntilCursorEmpty(t *testing.T) {
	page := 0
	pages := []struct {
		records []map[string]any
		cursor  string
	}{
		{records: []map[string]any{
			{"uri": "at://did:plc:example/site.standard.graph.subscription/3a", "cid": "b", "value": map[string]any{"publication": "at://pub/one"}},
		}, cursor: "c1"},
		{records: nil, cursor: "c2"},
		{records: []map[string]any{
			{"uri": "at://did:plc:example/site.standard.graph.subscription/3b", "cid": "b", "value": map[string]any{"publication": "at://pub/two"}},
		}, cursor: ""},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/xrpc/com.atproto.repo.listRecords" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("repo"); got != "did:plc:example" {
			t.Errorf("repo = %q", got)
		}
		if got := r.URL.Query().Get("collection"); got != "site.standard.graph.subscription" {
			t.Errorf("collection = %q", got)
		}
		if page >= len(pages) {
			t.Errorf("unexpected extra page request: %d", page)
			http.Error(w, "extra", http.StatusInternalServerError)
			return
		}
		p := pages[page]
		page++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"records": p.records, "cursor": p.cursor})
	}))
	defer srv.Close()

	out, err := (SessionWriter{}).ListRecords(context.Background(), newTestSession(t, srv), syntax.NSID("site.standard.graph.subscription"))
	if err != nil {
		t.Fatalf("ListRecords: %v", err)
	}
	if page != len(pages) {
		t.Errorf("pages fetched = %d, want %d: an empty page with a cursor still set continues, and stopping early would make the DELETE sweep miss duplicate records", page, len(pages))
	}
	if len(out) != 2 {
		t.Fatalf("records = %d, want 2", len(out))
	}
	if out[0].URI != "at://did:plc:example/site.standard.graph.subscription/3a" {
		t.Errorf("first record = %+v", out[0])
	}
	if pub, _ := out[1].Value["publication"].(string); pub != "at://pub/two" {
		t.Errorf("second record value = %+v", out[1].Value)
	}
}

func TestListRecords_PropagatesUpstreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"InvalidRequest","message":"bad collection"}`))
	}))
	defer srv.Close()

	_, err := (SessionWriter{}).ListRecords(context.Background(), newTestSession(t, srv), syntax.NSID("site.standard.graph.subscription"))
	if err == nil {
		t.Fatal("expected upstream error")
	}
}

func repoServer(t *testing.T, endpoint string, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if r.URL.Path != "/xrpc/"+endpoint {
			t.Errorf("path = %s", r.URL.Path)
		}
		h(w, r)
	}))
}

func assertRepoWriteBody(t *testing.T, got map[string]any, repo, collection, rkey, feedURL string) {
	t.Helper()
	if got["repo"] != repo {
		t.Errorf("repo = %v", got["repo"])
	}
	if got["collection"] != collection {
		t.Errorf("collection = %v", got["collection"])
	}
	if rkey == "" {
		if _, ok := got["rkey"]; ok {
			t.Errorf("unexpected rkey = %v", got["rkey"])
		}
	} else if got["rkey"] != rkey {
		t.Errorf("rkey = %v", got["rkey"])
	}
	record, ok := got["record"].(map[string]any)
	if !ok {
		t.Fatalf("record = %#v", got["record"])
	}
	if record["feedUrl"] != feedURL {
		t.Errorf("record.feedUrl = %v", record["feedUrl"])
	}
}
