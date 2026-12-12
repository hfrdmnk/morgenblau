package sync_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/atprepo"
	"app/atsession"
	"app/fetcher"
	"app/lexicon"
	"app/models"
	"app/safehttp"
	"app/services"
	"app/standardfeed"
	"app/syncengine"
	"app/tests"
)

const publication = "at://did:plc:publisher/site.standard.publication/3pub"

func rssRecord(feedURL string) map[string]any {
	return map[string]any{
		"$type":     lexicon.Subscription,
		"source":    map[string]any{"$type": lexicon.SourceRSS, "feedUrl": feedURL},
		"createdAt": "2026-11-01T08:00:00Z",
	}
}

func sidecarRecord(pub, title string) map[string]any {
	return map[string]any{
		"$type":     lexicon.Subscription,
		"source":    map[string]any{"$type": lexicon.SourceStandard, "publication": pub},
		"title":     title,
		"createdAt": "2026-11-01T08:00:00Z",
	}
}

func standardRecord(pub string) map[string]any {
	return map[string]any{
		"$type":       standardfeed.CollectionSubscription,
		"publication": pub,
		"createdAt":   "2026-11-01T08:00:00Z",
	}
}

func saveRecord(itemURL string) map[string]any {
	return map[string]any{
		"$type":     lexicon.Save,
		"itemUrl":   itemURL,
		"createdAt": "2026-11-01T08:00:00Z",
	}
}

var errTemporary = errors.New("temporary PDS failure")

type feedServer struct {
	*httptest.Server
	mu         sync.Mutex
	body       string
	status     int
	hits       int
	etag       string
	retryAfter string
}

func newFeedServer(t *testing.T, body string) *feedServer {
	t.Helper()
	f := &feedServer{body: body, status: http.StatusOK}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.hits++
		if f.retryAfter != "" {
			w.Header().Set("Retry-After", f.retryAfter)
		}
		if f.status != http.StatusOK {
			w.WriteHeader(f.status)
			return
		}
		if f.etag != "" {
			w.Header().Set("ETag", f.etag)
			if r.Header.Get("If-None-Match") == f.etag {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = w.Write([]byte(f.body))
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *feedServer) serve(status int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status, f.body = status, body
}

func (f *feedServer) requests() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits
}

func (f *feedServer) port() int {
	u, _ := url.Parse(f.URL)
	port, _ := strconv.Atoi(u.Port())
	return port
}

func rss(items string) string {
	return rssLinked("https://site.example.com/", items)
}

func rssLinked(link, items string) string {
	return `<rss version="2.0"><channel><title>Example Publication</title><link>` + link + `</link>` + items + `</channel></rss>`
}

func allowFeeds(client *laraveltest.Client, servers ...*feedServer) {
	ports := make([]int, 0, len(servers))
	for _, s := range servers {
		ports = append(ports, s.port())
	}
	services.From(client.Context()).Fetcher = fetcher.New(fetcher.WithSafeHTTPOptions(safehttp.WithAllowLoopbackPorts(ports...)))
}

func runOf(t *testing.T, ctx context.Context, id string) models.SyncRun {
	t.Helper()
	run, err := model.Find[models.SyncRun](ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func readerSubscriptions(t *testing.T, ctx context.Context, userID int64) map[string]models.Subscription {
	t.Helper()
	rows, err := model.Query[models.Subscription]().WhereEq("user_id", userID).Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]models.Subscription{}
	for _, row := range rows {
		out[row.Rkey] = row
	}
	return out
}

func readerSaves(t *testing.T, ctx context.Context, userID int64) map[string]models.Save {
	t.Helper()
	rows, err := model.Query[models.Save]().WhereEq("user_id", userID).Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]models.Save{}
	for _, row := range rows {
		out[row.Rkey] = row
	}
	return out
}

func noFetch(context.Context, string) error { return nil }

func syntaxNSID(collection string) syntax.NSID { return syntax.NSID(collection) }

func removeRecord(t *testing.T, pds *tests.PDS, collection, rkey string) {
	t.Helper()
	body := strings.NewReader(`{"repo":"did:plc:reader","collection":"` + collection + `","rkey":"` + rkey + `"}`)
	resp, err := http.Post(pds.URL+"/xrpc/com.atproto.repo.deleteRecord", "application/json", body)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if _, ok := pds.Records(collection)[rkey]; ok {
		t.Fatalf("%s/%s is still in the PDS", collection, rkey)
	}
}

type hookedRepo struct {
	syncengine.Repo
	mu            sync.Mutex
	beforeList    map[syntax.NSID]func(ctx context.Context)
	listCalls     map[syntax.NSID]int
	listErr       map[syntax.NSID]error
	deleteFailure map[string]int
	deletes       []string
}

func newHookedRepo() *hookedRepo {
	return &hookedRepo{Repo: atprepo.SessionWriter{}, beforeList: map[syntax.NSID]func(context.Context){}, listCalls: map[syntax.NSID]int{}, listErr: map[syntax.NSID]error{}, deleteFailure: map[string]int{}}
}

func (r *hookedRepo) ListRecords(ctx context.Context, sess *atsession.Session, collection syntax.NSID) ([]atprepo.ListedRecord, error) {
	r.mu.Lock()
	r.listCalls[collection]++
	hook, err := r.beforeList[collection], r.listErr[collection]
	r.mu.Unlock()
	if hook != nil {
		hook(ctx)
	}
	if err != nil {
		return nil, err
	}
	return r.Repo.ListRecords(ctx, sess, collection)
}

func (r *hookedRepo) DeleteRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey string) error {
	r.mu.Lock()
	r.deletes = append(r.deletes, rkey)
	fail := r.deleteFailure[rkey] > 0
	if fail {
		r.deleteFailure[rkey]--
	}
	r.mu.Unlock()
	if fail {
		return errTemporary
	}
	return r.Repo.DeleteRecord(ctx, sess, collection, rkey)
}

func (r *hookedRepo) calls(collection syntax.NSID) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.listCalls[collection]
}
