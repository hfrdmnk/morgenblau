package tests

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bluesky-social/indigo/atproto/atcrypto"
	"github.com/bluesky-social/indigo/atproto/auth/oauth"
	"github.com/bluesky-social/indigo/atproto/identity"
	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/crypt"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/atsession"
	"app/database/factories"
	"app/models"
	"app/oauth/scopes"
	"app/oauth/store"
	"app/profiles"
	"app/readers"
	"app/safehttp"
	"app/services"
	"app/standardfeed"
)

var ReaderScopes = []string{"atproto", scopes.StandardSubscription}

type PDS struct {
	*httptest.Server

	mu          sync.Mutex
	accounts    map[syntax.DID]string
	records     map[string]map[string]storedRecord
	commits     []Commit
	rev         int
	seq         int
	failCommits bool
	racedReads  map[string]bool
	dev         devAccount

	refuseAfter      int
	refuseStatus     int
	spaces           bool
	private          bool
	spaceDenied      bool
	space            *spaceState
	spaceCreations   int
	foreign          map[string]map[string]storedRecord
	noSpaceService   bool
	noKEMKey         bool
	proxiedSpaces    bool
	brokenSpaces     map[string]bool
	requested        []string
	requestedClients []string
}

type Commit struct {
	Method string
	Writes []Write
}

type Write struct {
	Action     string
	Collection string
	Rkey       string
	Record     map[string]any
}

type storedRecord struct {
	cid   string
	value map[string]any
}

type devAccount struct {
	did                syntax.DID
	handle, password   string
	access, refresh    string
	sessions, refreshs int
}

func SignIn(t testing.TB, client *laraveltest.Client, states ...func(*models.User)) (*laraveltest.Client, models.User, *PDS) {
	t.Helper()
	user := client.Create(factories.User, states...)
	pds := NewPDS(t)
	pds.Install(client)
	return pds.SignIn(t, client, user), user, pds
}

func NewPDS(t testing.TB) *PDS {
	p := &PDS{accounts: map[syntax.DID]string{}, records: map[string]map[string]storedRecord{}}
	p.Server = httptest.NewServer(http.HandlerFunc(p.serve))
	t.Cleanup(p.Close)
	return p
}

func (p *PDS) Port() int {
	u, _ := url.Parse(p.URL)
	port, _ := strconv.Atoi(u.Port())
	return port
}

func (p *PDS) Client() *http.Client {
	return safehttp.NewClient(10*time.Second, 5, safehttp.WithAllowLoopbackPorts(p.Port()))
}

func (p *PDS) Install(client *laraveltest.Client) {
	svc := services.From(client.Context())
	httpClient := p.Client()
	directory := pdsDirectory{p}
	config := oauth.NewLocalhostConfig("http://127.0.0.1/oauth/callback", ReaderScopes)
	svc.SafeClient = httpClient
	svc.Identity = directory
	svc.Publications = standardfeed.NewClient(directory, httpClient, svc.XRPCCooldown)
	svc.Sessions = atsession.NewManager(services.NewOAuthApp(&config, httpClient, directory), nil, httpClient, store.Store{}, svc.XRPCCooldown)
	svc.Profiles = profiles.New(directory, profiles.PDSFetcher{Client: httpClient, Cooldown: svc.XRPCCooldown})
}

func (p *PDS) SignIn(t testing.TB, client *laraveltest.Client, user models.User) *laraveltest.Client {
	t.Helper()
	did := syntax.DID(user.DID)
	handle := user.DID
	if user.Handle != nil {
		handle = *user.Handle
	}
	p.AddAccount(did, handle)
	sessionID := p.OAuthSession(t, client, user)
	return client.WithSession(map[string]any{readers.SessionKey: sessionID}).ActingAs(&user)
}

func (p *PDS) OAuthSession(t testing.TB, client *laraveltest.Client, user models.User) string {
	t.Helper()
	key, err := atcrypto.GeneratePrivateKeyP256()
	if err != nil {
		t.Fatal(err)
	}
	sessionID := "session-" + strconv.FormatInt(user.ID, 10) + "-" + strconv.Itoa(p.nextSeq())
	row := models.OAuthSession{
		UserID:    user.ID,
		SessionID: sessionID,
		Data: crypt.NewEncrypted(oauth.ClientSessionData{
			AccountDID:              syntax.DID(user.DID),
			SessionID:               sessionID,
			HostURL:                 p.URL,
			AuthServerURL:           p.URL,
			AuthServerTokenEndpoint: p.URL + "/oauth/token",
			Scopes:                  ReaderScopes,
			AccessToken:             "access-" + sessionID,
			RefreshToken:            "refresh-" + sessionID,
			DPoPPrivateKeyMultibase: key.Multibase(),
		}),
	}
	if err := model.Create(client.Context(), &row); err != nil {
		t.Fatal(err)
	}
	return sessionID
}

func (p *PDS) AddAccount(did syntax.DID, handle string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.accounts[did] = handle
}

func (p *PDS) DevAccount(did syntax.DID, handle, password string) {
	p.AddAccount(did, handle)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.dev = devAccount{did: did, handle: handle, password: password}
}

func (p *PDS) DevSessions() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.dev.sessions
}

func (p *PDS) Put(collection, rkey string, record map[string]any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.rev++
	if p.private && keptPrivate(collection) {
		p.space.writes++
		p.setSpace(collection, rkey, record)
		return
	}
	p.set(collection, rkey, record)
}

func (p *PDS) Delete(collection, rkey string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.rev++
	delete(p.records[collection], rkey)
}

func (p *PDS) Records(collection string) map[string]map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := map[string]map[string]any{}
	for rkey, record := range p.records[collection] {
		out[rkey] = record.value
	}
	return out
}

func (p *PDS) Commits() []Commit {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.commits)
}

func (p *PDS) ChangeAfterRead(collection, rkey string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.racedReads == nil {
		p.racedReads = map[string]bool{}
	}
	p.racedReads[collection+"/"+rkey] = true
}

func (p *PDS) FailCommits(fail bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.failCommits = fail
}

func (p *PDS) serve(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if did, ok := strings.CutPrefix(r.URL.Path, "/did:"); ok {
		p.didDocument(w, syntax.DID("did:"+did))
		return
	}
	if p.serveOAuth(w, r) {
		return
	}
	method, ok := strings.CutPrefix(r.URL.Path, "/xrpc/")
	if !ok {
		http.NotFound(w, r)
		return
	}
	if p.spaces && isSpaceMethod(method) {
		p.serveSpace(w, r, method)
		return
	}
	if p.noSpaceService && isSpaceMethod(method) {
		failWith(w, http.StatusBadRequest, "InvalidRequest", "No service configured for "+method)
		return
	}
	if p.proxiedSpaces && isSpaceMethod(method) {
		failWith(w, http.StatusForbidden, "ScopeMissingError", `Missing required scope "rpc:`+method+`?aud=did:web:api.example.com%23bsky_appview"`)
		return
	}
	query := r.URL.Query()
	switch method {
	case "com.atproto.identity.resolveHandle":
		for did, handle := range p.accounts {
			if handle == query.Get("handle") {
				reply(w, map[string]string{"did": did.String()})
				return
			}
		}
		fail(w, http.StatusBadRequest, "HandleNotFound")
	case "com.atproto.server.createSession":
		p.createSession(w, r)
	case "com.atproto.server.refreshSession":
		p.refreshSession(w, r)
	case "com.atproto.server.deleteSession":
		reply(w, map[string]any{})
	case "com.atproto.server.getSession":
		did := p.dev.did
		reply(w, map[string]string{"did": did.String(), "handle": p.accounts[did]})
	case "com.atproto.sync.getLatestCommit":
		reply(w, map[string]string{"cid": p.head(), "rev": strconv.Itoa(p.rev)})
	case "com.atproto.repo.getRecord":
		record, ok := p.records[query.Get("collection")][query.Get("rkey")]
		if !ok {
			fail(w, http.StatusBadRequest, "RecordNotFound")
			return
		}
		reply(w, map[string]any{"uri": p.uri(query.Get("repo"), query.Get("collection"), query.Get("rkey")), "cid": record.cid, "value": record.value})
		if key := query.Get("collection") + "/" + query.Get("rkey"); p.racedReads[key] {
			delete(p.racedReads, key)
			p.rev++
			p.set(query.Get("collection"), query.Get("rkey"), record.value)
		}
	case "com.atproto.repo.listRecords":
		p.listRecords(w, query)
	case "com.atproto.repo.createRecord", "com.atproto.repo.putRecord", "com.atproto.repo.deleteRecord", "com.atproto.repo.applyWrites":
		p.commit(w, r, method)
	default:
		fail(w, http.StatusNotImplemented, "MethodNotImplemented")
	}
}

func (p *PDS) didDocument(w http.ResponseWriter, did syntax.DID) {
	handle, ok := p.accounts[did]
	if !ok {
		http.NotFound(w, nil)
		return
	}
	reply(w, p.identity(did, handle).DIDDocument())
}

func (p *PDS) identity(did syntax.DID, handle string) *identity.Identity {
	ident := &identity.Identity{
		DID:         did,
		Handle:      syntax.Handle(handle),
		AlsoKnownAs: []string{"at://" + handle},
		Services:    map[string]identity.ServiceEndpoint{"atproto_pds": {Type: "AtprotoPersonalDataServer", URL: p.URL}},
	}
	if !p.noKEMKey {
		ident.Keys = map[string]identity.VerificationMethod{"atproto_kem": {Type: "Multikey", PublicKeyMultibase: "zDnaeExampleKEMKey"}}
	}
	return ident
}

func (p *PDS) createSession(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Identifier string `json:"identifier"`
		Password   string `json:"password"`
	}
	if json.UnmarshalRead(r.Body, &body) != nil || p.dev.did == "" || body.Identifier != p.dev.handle || body.Password != p.dev.password {
		fail(w, http.StatusUnauthorized, "AuthenticationRequired")
		return
	}
	p.dev.sessions++
	p.dev.access, p.dev.refresh = "dev-access-"+strconv.Itoa(p.dev.sessions), "dev-refresh-"+strconv.Itoa(p.dev.sessions)
	reply(w, map[string]string{"did": p.dev.did.String(), "handle": p.dev.handle, "accessJwt": p.dev.access, "refreshJwt": p.dev.refresh})
}

func (p *PDS) refreshSession(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+p.dev.refresh {
		fail(w, http.StatusBadRequest, "ExpiredToken")
		return
	}
	p.dev.refreshs++
	p.dev.access, p.dev.refresh = p.dev.access+"-r", p.dev.refresh+"-r"
	reply(w, map[string]string{"did": p.dev.did.String(), "handle": p.dev.handle, "accessJwt": p.dev.access, "refreshJwt": p.dev.refresh})
}

func (p *PDS) listRecords(w http.ResponseWriter, query url.Values) {
	collection := query.Get("collection")
	records := []map[string]any{}
	for _, rkey := range slices.Sorted(maps.Keys(p.records[collection])) {
		record := p.records[collection][rkey]
		records = append(records, map[string]any{"uri": p.uri(query.Get("repo"), collection, rkey), "cid": record.cid, "value": record.value})
	}
	reply(w, map[string]any{"records": records})
}

type writeBody struct {
	Repo       string         `json:"repo"`
	Collection string         `json:"collection"`
	Rkey       string         `json:"rkey"`
	Record     map[string]any `json:"record"`
	SwapRecord *string        `json:"swapRecord"`
	SwapCommit *string        `json:"swapCommit"`
	Writes     []struct {
		Type       string         `json:"$type"`
		Collection string         `json:"collection"`
		Rkey       string         `json:"rkey"`
		Value      map[string]any `json:"value"`
	} `json:"writes"`
}

func (p *PDS) commit(w http.ResponseWriter, r *http.Request, method string) {
	var body writeBody
	if err := json.UnmarshalRead(r.Body, &body); err != nil {
		fail(w, http.StatusBadRequest, "InvalidRequest")
		return
	}
	commit := Commit{Method: method, Writes: body.writes(method, p.nextRkey)}
	p.commits = append(p.commits, commit)
	if p.refused(w) {
		return
	}
	switch {
	case p.failCommits:
		fail(w, http.StatusInternalServerError, "InternalServerError")
		return
	case body.SwapCommit != nil && *body.SwapCommit != p.head():
		fail(w, http.StatusBadRequest, "InvalidSwap")
		return
	case body.SwapRecord != nil && *body.SwapRecord != p.records[body.Collection][body.Rkey].cid:
		fail(w, http.StatusBadRequest, "InvalidSwap")
		return
	}
	for _, write := range commit.Writes {
		if _, exists := p.records[write.Collection][write.Rkey]; write.Action == "delete" && !exists && method == "com.atproto.repo.applyWrites" {
			fail(w, http.StatusBadRequest, "InvalidRequest")
			return
		}
	}
	p.rev++
	results := make([]map[string]string, 0, len(commit.Writes))
	for _, write := range commit.Writes {
		if write.Action == "delete" {
			delete(p.records[write.Collection], write.Rkey)
			results = append(results, map[string]string{"$type": "com.atproto.repo.applyWrites#deleteResult"})
			continue
		}
		cid := p.set(write.Collection, write.Rkey, write.Record)
		results = append(results, map[string]string{"$type": "com.atproto.repo.applyWrites#createResult", "uri": p.uri(body.Repo, write.Collection, write.Rkey), "cid": cid})
	}
	switch method {
	case "com.atproto.repo.applyWrites":
		reply(w, map[string]any{"results": results})
	case "com.atproto.repo.deleteRecord":
		reply(w, map[string]any{})
	default:
		reply(w, map[string]string{"uri": results[0]["uri"], "cid": results[0]["cid"]})
	}
}

func (b writeBody) writes(method string, nextRkey func() string) []Write {
	switch method {
	case "com.atproto.repo.applyWrites", "com.atproto.space.applyWrites":
		writes := make([]Write, 0, len(b.Writes))
		for _, op := range b.Writes {
			action := op.Type[strings.LastIndex(op.Type, "#")+1:]
			rkey := op.Rkey
			if rkey == "" {
				rkey = nextRkey()
			}
			writes = append(writes, Write{Action: action, Collection: op.Collection, Rkey: rkey, Record: op.Value})
		}
		return writes
	case "com.atproto.repo.deleteRecord", "com.atproto.space.deleteRecord":
		return []Write{{Action: "delete", Collection: b.Collection, Rkey: b.Rkey}}
	case "com.atproto.repo.putRecord", "com.atproto.space.putRecord":
		return []Write{{Action: "update", Collection: b.Collection, Rkey: b.Rkey, Record: b.Record}}
	}
	rkey := b.Rkey
	if rkey == "" {
		rkey = nextRkey()
	}
	return []Write{{Action: "create", Collection: b.Collection, Rkey: rkey, Record: b.Record}}
}

func (p *PDS) set(collection, rkey string, record map[string]any) string {
	if p.records[collection] == nil {
		p.records[collection] = map[string]storedRecord{}
	}
	cid := fmt.Sprintf("bafy%s%d", rkey, p.rev)
	p.records[collection][rkey] = storedRecord{cid: cid, value: record}
	return cid
}

func (p *PDS) head() string { return "bafyhead" + strconv.Itoa(p.rev) }

func (p *PDS) uri(repo, collection, rkey string) string {
	return "at://" + repo + "/" + collection + "/" + rkey
}

func (p *PDS) nextRkey() string {
	p.seq++
	return "3fake" + strconv.Itoa(p.seq)
}

func (p *PDS) nextSeq() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.seq++
	return p.seq
}

type pdsDirectory struct{ pds *PDS }

func (d pdsDirectory) LookupDID(_ context.Context, did syntax.DID) (*identity.Identity, error) {
	d.pds.mu.Lock()
	defer d.pds.mu.Unlock()
	handle, ok := d.pds.accounts[did]
	if !ok {
		return nil, identity.ErrDIDNotFound
	}
	return d.pds.identity(did, handle), nil
}

func (d pdsDirectory) LookupHandle(ctx context.Context, handle syntax.Handle) (*identity.Identity, error) {
	d.pds.mu.Lock()
	var found syntax.DID
	for did, h := range d.pds.accounts {
		if h == handle.String() {
			found = did
		}
	}
	d.pds.mu.Unlock()
	if found == "" {
		return nil, identity.ErrHandleNotFound
	}
	return d.LookupDID(ctx, found)
}

func (d pdsDirectory) Lookup(ctx context.Context, atid syntax.AtIdentifier) (*identity.Identity, error) {
	if did, err := atid.AsDID(); err == nil {
		return d.LookupDID(ctx, did)
	}
	handle, err := atid.AsHandle()
	if err != nil {
		return nil, err
	}
	return d.LookupHandle(ctx, handle)
}

func (pdsDirectory) Purge(context.Context, syntax.AtIdentifier) error { return nil }

func reply(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.MarshalEncode(jsontext.NewEncoder(w), body)
}

func fail(w http.ResponseWriter, status int, name string) {
	failWith(w, status, name, name)
}

func failWith(w http.ResponseWriter, status int, name, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.MarshalEncode(jsontext.NewEncoder(w), map[string]string{"error": name, "message": message})
}
