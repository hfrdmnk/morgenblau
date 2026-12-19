package sources_test

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.laravel.com/eventtest"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/events"
	"app/lexicon"
	"app/models"
	"app/standardfeed"
	"app/tests"
)

type pdsRoute struct {
	name       string
	pattern    string
	method     string
	path       string
	body       map[string]any
	seed       func(t *testing.T, client *laraveltest.Client, user models.User, pds *tests.PDS)
	invalid    string
	maxCommits int
	mirrors    bool
	bulk       bool
	reported   func(t *testing.T, env routeEnv) bool
	pdsAfter   func(t *testing.T, pds *tests.PDS)
	split      bool
	public     bool
}

type storageMode struct {
	name    string
	prepare func(pds *tests.PDS)
}

var storageModes = []storageMode{
	{name: "public", prepare: func(*tests.PDS) {}},
	{name: "private", prepare: (*tests.PDS).KeepPrivate},
}

var pdsRoutes = []pdsRoute{
	{
		name: "add feed", pattern: "POST /sources", method: http.MethodPost, path: "/sources",
		body:       map[string]any{"feedUrl": "https://feeds.example.com/a.xml", "title": "Example Feed", "siteUrl": "https://feeds.example.com"},
		maxCommits: 1, mirrors: true,
	},
	{
		name: "add customized publication", pattern: "POST /sources", method: http.MethodPost, path: "/sources",
		body:       map[string]any{"publication": publication, "title": "Example Publication", "tags": []string{"news"}},
		maxCommits: 1, mirrors: true, split: true,
		pdsAfter: func(t *testing.T, pds *tests.PDS) {
			if len(pds.Records(standardfeed.CollectionSubscription)) != 1 || len(pds.Records(lexicon.Subscription))+len(pds.SpaceRecords(lexicon.Subscription)) != 1 {
				t.Errorf("PDS = %v %v %v, want the existence record and its sidecar", pds.Records(standardfeed.CollectionSubscription), pds.Records(lexicon.Subscription), pds.SpaceRecords(lexicon.Subscription))
			}
		},
	},
	{
		name: "add feed for a site followed as a publication", pattern: "POST /sources", method: http.MethodPost, path: "/sources",
		body: map[string]any{"feedUrl": "https://feeds.example.com/c.xml", "siteUrl": "https://feeds.example.com/"},
		seed: func(t *testing.T, client *laraveltest.Client, user models.User, pds *tests.PDS) {
			site := "https://feeds.example.com"
			seedPublication(t, client, user, pds, &site)
		},
		invalid: "subscription",
	},
	{
		name: "add publication for a site followed as a feed", pattern: "POST /sources", method: http.MethodPost, path: "/sources",
		body:    map[string]any{"publication": "at://did:plc:publisher/site.standard.publication/3other", "siteUrl": "https://feeds.example.com"},
		seed:    seedFeedRoute,
		invalid: "subscription",
	},
	{
		name: "edit feed", pattern: "PATCH /sources/{rkey}", method: http.MethodPatch, path: "/sources/3feed",
		body: map[string]any{"title": "Renamed", "tags": []string{"later"}}, seed: seedFeedRoute,
		maxCommits: 1, mirrors: true,
	},
	{
		name: "repoint feed", pattern: "PATCH /sources/{rkey}", method: http.MethodPatch, path: "/sources/3feed",
		body: map[string]any{"feedUrl": "https://feeds.example.com/b.xml"}, seed: seedFeedRoute,
		maxCommits: 1, mirrors: true,
	},
	{
		name: "edit publication", pattern: "PATCH /sources/{rkey}", method: http.MethodPatch, path: "/sources/3std",
		body: map[string]any{"title": "Renamed"}, seed: seedPublicationRoute,
		maxCommits: 1, mirrors: true,
	},
	{
		name: "remove feed", pattern: "DELETE /sources/{rkey}", method: http.MethodDelete, path: "/sources/3feed",
		seed:       seedFeedRoute,
		maxCommits: 1, mirrors: true,
	},
	{
		name: "remove publication with duplicate and sidecar", pattern: "DELETE /sources/{rkey}", method: http.MethodDelete, path: "/sources/3std",
		seed:       seedPublicationRoute,
		maxCommits: 1, mirrors: true, split: true,
		pdsAfter: func(t *testing.T, pds *tests.PDS) {
			if len(pds.Records(standardfeed.CollectionSubscription)) != 0 || len(pds.Records(lexicon.Subscription))+len(pds.SpaceRecords(lexicon.Subscription)) != 0 {
				t.Errorf("PDS = %v %v %v, want the existence records and sidecar gone", pds.Records(standardfeed.CollectionSubscription), pds.Records(lexicon.Subscription), pds.SpaceRecords(lexicon.Subscription))
			}
		},
	},
	{
		name: "save url", pattern: "POST /saves", method: http.MethodPost, path: "/saves",
		body:       map[string]any{"itemUrl": "https://blog.example.com/post", "feedUrl": "https://blog.example.com/feed.xml"},
		maxCommits: 1, mirrors: true,
	},
	{
		name: "save url already saved", pattern: "POST /saves", method: http.MethodPost, path: "/saves",
		body: map[string]any{"itemUrl": "https://blog.example.com/post"}, seed: seedSaveRoute,
	},
	{
		name: "save url the lexicon rejects", pattern: "POST /saves", method: http.MethodPost, path: "/saves",
		body: map[string]any{"itemUrl": "not-a-url"}, invalid: "invalid_record",
	},
	{
		name: "tag save", pattern: "PATCH /saves/{rkey}", method: http.MethodPatch, path: "/saves/3save",
		body: map[string]any{"tags": []string{"later"}}, seed: seedSaveRoute,
		maxCommits: 1, mirrors: true,
	},
	{
		name: "remove save", pattern: "DELETE /saves/{rkey}", method: http.MethodDelete, path: "/saves/3save",
		seed:       seedSaveRoute,
		maxCommits: 1, mirrors: true,
	},
	{
		name: "import a batch of feeds", pattern: "POST /sources/import", method: http.MethodPost, path: "/sources/import",
		body: map[string]any{"sources": []map[string]any{
			{"feedUrl": "https://feeds.example.com/a.xml", "title": "Example Feed", "tags": []string{"news"}},
			{"feedUrl": "https://feeds.example.com/b.xml"},
		}},
		maxCommits: 2, mirrors: true, bulk: true, reported: importFailuresReported,
	},
	{
		name: "follow a recommended feed", pattern: "POST /user/{did}/recommendations/follows", method: http.MethodPost, path: "/user/" + curatorDID + "/recommendations/follows",
		body: map[string]any{"sources": []string{"https://feeds.example.com/a.xml"}}, seed: seedRecommendationsRoute,
		maxCommits: 1, mirrors: true,
	},
	{
		name: "follow every recommended feed", pattern: "POST /user/{did}/recommendations/follows", method: http.MethodPost, path: "/user/" + curatorDID + "/recommendations/follows",
		body: map[string]any{"sources": []string{"https://feeds.example.com/a.xml", "https://feeds.example.com/b.xml"}}, seed: seedRecommendationsRoute,
		maxCommits: 2, mirrors: true, bulk: true, reported: followFailuresReported,
	},
	{
		name: "publish recommendations", pattern: "PUT /sources/recommendations", method: http.MethodPut, path: "/sources/recommendations",
		body: map[string]any{"name": "Example Picks", "sources": []string{"https://feeds.example.com/a.xml"}}, seed: seedFeedRoute,
		maxCommits: 1, mirrors: true, public: true,
		pdsAfter: func(t *testing.T, pds *tests.PDS) {
			if len(pds.Records(lexicon.Collection)) != 1 || len(pds.SpaceRecords(lexicon.Collection)) != 0 {
				t.Errorf("PDS = %v %v, want the recommendations in the public repository for every reader", pds.Records(lexicon.Collection), pds.SpaceRecords(lexicon.Collection))
			}
		},
	},
	{
		name: "recommend a source the reader does not follow", pattern: "PUT /sources/recommendations", method: http.MethodPut, path: "/sources/recommendations",
		body: map[string]any{"sources": []string{"https://elsewhere.example.com/feed.xml"}}, seed: seedFeedRoute,
		invalid: "sources",
	},
	{
		name: "follow a source the recommendations leave out", pattern: "POST /user/{did}/recommendations/follows", method: http.MethodPost, path: "/user/" + curatorDID + "/recommendations/follows",
		body: map[string]any{"sources": []string{"https://elsewhere.example.com/feed.xml"}}, seed: seedRecommendationsRoute,
		invalid: "sources",
	},
}

func (route pdsRoute) commitsIn(mode storageMode) int {
	if route.split && mode.name == "private" {
		return route.maxCommits + 1
	}
	return route.maxCommits
}

func seedSaveRoute(t *testing.T, client *laraveltest.Client, user models.User, pds *tests.PDS) {
	pds.Put(lexicon.Save, "3save", map[string]any{"itemUrl": "https://blog.example.com/post", "createdAt": seededAt})
	client.Create(factories.Save.For("user", user), func(s *models.Save) {
		s.Rkey, s.AtURI, s.ItemURL = "3save", "at://"+user.DID+"/"+lexicon.Save+"/3save", "https://blog.example.com/post"
	})
}

func importFailuresReported(t *testing.T, env routeEnv) bool {
	t.Helper()
	result := env.reader.Get("/settings/import").AssertOK().Flash[struct {
		Failures []map[string]string `json:"failures"`
	}]("imported")
	return len(result.Failures) > 0
}

func followFailuresReported(t *testing.T, env routeEnv) bool {
	t.Helper()
	result := env.reader.Get("/sources").AssertOK().Flash[struct {
		Failed []string `json:"failed"`
	}]("followed")
	return len(result.Failed) > 0
}

func seedRecommendationsRoute(t *testing.T, client *laraveltest.Client, _ models.User, _ *tests.PDS) {
	seedRecommendations(t, client, "https://feeds.example.com/a.xml", "https://feeds.example.com/b.xml")
}

func seedFeedRoute(t *testing.T, client *laraveltest.Client, user models.User, pds *tests.PDS) {
	seedFeed(t, client, user, pds, "3feed", "https://feeds.example.com/a.xml")
}

func seedPublicationRoute(t *testing.T, client *laraveltest.Client, user models.User, pds *tests.PDS) {
	seedPublication(t, client, user, pds, nil)
}

type routeEnv struct {
	client *laraveltest.Client
	reader *laraveltest.Client
	pds    *tests.PDS
	events *eventtest.Fake
}

func eachRoute(t *testing.T, run func(t *testing.T, route pdsRoute, mode storageMode)) {
	for _, mode := range storageModes {
		for _, route := range pdsRoutes {
			t.Run(mode.name+"/"+route.name, func(t *testing.T) {
				run(t, route, mode)
			})
		}
	}
}

func newRouteEnv(t *testing.T, route pdsRoute, mode storageMode) routeEnv {
	t.Helper()
	client := tests.New(t)
	dispatched := eventtest.New(client, eventtest.Only(events.ReaderNeedsSync{}, events.FeedNeedsFetch{}))
	reader, user, pds := tests.SignIn(t, client)
	mode.prepare(pds)
	if route.seed != nil {
		route.seed(t, client, user, pds)
	}
	return routeEnv{client: client, reader: reader, pds: pds, events: dispatched}
}

func (env routeEnv) serve(t *testing.T, route pdsRoute) *responseCheck {
	t.Helper()
	res := send(t, env.reader, route.method, route.path, route.body)
	errs := tests.SessionErrors(res)
	return &responseCheck{status: res.Status, body: res.Body, invalid: func(field string) bool {
		if field == "" {
			return len(errs) > 0
		}
		return len(errs[field]) > 0
	}}
}

type responseCheck struct {
	status  int
	body    string
	invalid func(field string) bool
}

func repairs(env routeEnv) int {
	count := 0
	for _, e := range env.events.Dispatched[events.ReaderNeedsSync]() {
		if e.Trigger == events.SyncRepair {
			count++
		}
	}
	return count
}

func assertKeptPrivate(t *testing.T, pds *tests.PDS, committed bool) {
	t.Helper()
	inSpace := false
	for _, commit := range pds.Commits() {
		inSpace = inSpace || strings.HasPrefix(commit.Method, "com.atproto.space.")
		for _, write := range commit.Writes {
			if strings.HasPrefix(commit.Method, "com.atproto.repo.") && (write.Collection == lexicon.Subscription || write.Collection == lexicon.Save) {
				t.Errorf("%s wrote %s/%s to the public repository; a private reader's sources and saves stay in their space", commit.Method, write.Collection, write.Rkey)
			}
		}
	}
	if committed && !inSpace {
		t.Errorf("no commit reached the space; a private reader's write goes to their space")
	}
}

func TestPDSRoutesCommitAtMostOnceThenMirror(t *testing.T) {
	eachRoute(t, func(t *testing.T, route pdsRoute, mode storageMode) {
		env := newRouteEnv(t, route, mode)
		before := snapshot(t, env.client)
		res := env.serve(t, route)

		if res.status != http.StatusSeeOther && res.status != http.StatusFound {
			t.Fatalf("status = %d, want a redirect back; body = %s", res.status, res.body)
		}
		if route.invalid != "" && !res.invalid(route.invalid) {
			t.Errorf("want an error on %s", route.invalid)
		}
		if route.invalid == "" && res.invalid("") {
			t.Errorf("want no errors")
		}
		if route.reported != nil && route.reported(t, env) {
			t.Errorf("a source reported a failure; a bulk route commits every source it was given")
		}
		if got, want := len(env.pds.Commits()), route.commitsIn(mode); got > want {
			t.Errorf("PDS commits = %d, want at most %d; one commit per request keeps a reported failure meaning nothing committed (law 1)", got, want)
		}
		if changed := snapshot(t, env.client) != before; changed != route.mirrors {
			t.Errorf("index changed = %v, want %v", changed, route.mirrors)
		}
		if got := repairs(env); got != 0 {
			t.Errorf("repair dispatches = %d, want 0 when the mirror succeeds", got)
		}
		if route.pdsAfter != nil {
			route.pdsAfter(t, env.pds)
		}
		if mode.name == "private" {
			assertKeptPrivate(t, env.pds, route.mirrors && !route.public)
		}
	})
}

func TestPDSRoutesLeaveTheIndexUntouchedWhenTheCommitFails(t *testing.T) {
	eachRoute(t, func(t *testing.T, route pdsRoute, mode storageMode) {
		env := newRouteEnv(t, route, mode)
		env.pds.FailCommits(true)
		before := snapshot(t, env.client)
		res := env.serve(t, route)

		if after := snapshot(t, env.client); after != before {
			t.Errorf("index changed after a failed commit; it may only mirror a committed PDS write (law 1):\nbefore %s\nafter  %s", before, after)
		}
		if len(env.pds.Commits()) > 0 && !res.invalid("") && (route.reported == nil || !route.reported(t, env)) {
			t.Errorf("status = %d with no errors after the commit failed, want a reported failure", res.status)
		}
		if got := repairs(env); got != 0 {
			t.Errorf("repair dispatches = %d, want 0 when nothing committed", got)
		}
		env.events.AssertNotDispatched(func(events.FeedNeedsFetch) bool { return true })
		if mode.name == "private" {
			assertKeptPrivate(t, env.pds, false)
		}
	})
}

func TestPDSRoutesReportACommittedWriteWhenTheMirrorFails(t *testing.T) {
	eachRoute(t, func(t *testing.T, route pdsRoute, mode storageMode) {
		if !route.mirrors {
			return
		}
		env := newRouteEnv(t, route, mode)
		failMirrors(t, env.client)
		res := env.serve(t, route)

		if (res.status != http.StatusSeeOther && res.status != http.StatusFound) || res.invalid("") {
			t.Fatalf("status = %d, want a clean redirect back; a committed PDS write must be reported as committed. body = %s", res.status, res.body)
		}
		if len(env.pds.Commits()) == 0 {
			t.Fatal("no PDS commit reached the PDS")
		}
		want := 1
		if route.bulk {
			want = len(env.pds.Commits())
		}
		if got := repairs(env); got != want {
			t.Errorf("repair dispatches = %d, want %d, one per mirrored write", got, want)
		}
	})
}

type routeInfo struct {
	Methods    []string `json:"methods"`
	URI        string   `json:"uri"`
	Handler    string   `json:"handler"`
	Middleware []string `json:"middleware"`
}

func TestEveryPDSRouteCarriesTheBudgetAndIsDrivenByTheRouteChecks(t *testing.T) {
	client := tests.New(t)
	var routes []routeInfo
	if err := json.Unmarshal([]byte(client.Command("route:list --json").Stdout), &routes); err != nil {
		t.Fatal(err)
	}
	reaching := handlersReachingThePDS(t)
	if len(reaching) == 0 {
		t.Fatal("found no handler that reaches the PDS; restore discovery so law 1 checks the real write paths")
	}

	driven, bulk := map[string]bool{}, map[string]bool{}
	for _, route := range pdsRoutes {
		driven[route.pattern] = true
		bulk[route.pattern] = bulk[route.pattern] || route.bulk
	}
	wired := map[string]bool{}
	for _, route := range routes {
		budgeted := slices.Contains(route.Middleware, "app/pds.OneCommitPerRequest")
		if !reaching[route.Handler] && !budgeted {
			continue
		}
		for _, method := range route.Methods {
			pattern := method + " " + route.URI
			if !budgeted && !bulk[pattern] {
				t.Errorf("%s reaches the PDS without pds.OneCommitPerRequest; every PDS route commits at most once, or once per source in a bulk row of pdsRoutes (law 1)", pattern)
			}
			if !slices.Contains(route.Middleware, "app/readers.HoldSession") {
				t.Errorf("%s reaches the PDS without readers.HoldSession", pattern)
			}
			wired[pattern] = true
			if !driven[pattern] {
				t.Errorf("%s reaches the PDS but pdsRoutes never drives it; law 1's route checks cover only routes in that table", pattern)
			}
		}
	}
	for pattern := range driven {
		if !wired[pattern] {
			t.Errorf("pdsRoutes drives %s, which no longer reaches the PDS; drop the stale row", pattern)
		}
	}
}

func handlersReachingThePDS(t *testing.T) map[string]bool {
	t.Helper()
	root := filepath.Join("..", "..", "..", "handlers")
	dirs, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	reaching := map[string]bool{}
	for _, dir := range dirs {
		if !dir.IsDir() {
			continue
		}
		packages, err := parser.ParseDir(token.NewFileSet(), filepath.Join(root, dir.Name()), func(info os.FileInfo) bool {
			return !strings.HasSuffix(info.Name(), "_test.go")
		}, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, pkg := range packages {
			for name := range functionsReachingThePDS(pkg) {
				reaching["app/handlers/"+dir.Name()+"."+name] = true
			}
		}
	}
	return reaching
}

func functionsReachingThePDS(pkg *ast.Package) map[string]bool {
	bodies := map[string]*ast.BlockStmt{}
	imports := map[string]bool{}
	for _, file := range pkg.Files {
		for _, spec := range file.Imports {
			path, _ := strconv.Unquote(spec.Path.Value)
			if path != "app/pds" && path != "app/atprepo" {
				continue
			}
			name := filepath.Base(path)
			if spec.Name != nil {
				name = spec.Name.Name
			}
			imports[name] = true
		}
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Body != nil {
				bodies[fn.Name.Name] = fn.Body
			}
		}
	}
	reaching := map[string]bool{}
	for changed := true; changed; {
		changed = false
		for name, body := range bodies {
			if reaching[name] {
				continue
			}
			ast.Inspect(body, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.SelectorExpr:
					if x, ok := n.X.(*ast.Ident); ok && imports[x.Name] {
						reaching[name] = true
					}
				case *ast.Ident:
					if reaching[n.Name] && n.Name != name {
						reaching[name] = true
					}
				}
				return !reaching[name]
			})
			changed = changed || reaching[name]
		}
	}
	return reaching
}
