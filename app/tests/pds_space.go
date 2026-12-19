package tests

import (
	"encoding/json/v2"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"app/lexicon"
)

type spaceState struct {
	records map[string]map[string]storedRecord
	writes  int
}

const grantToken = "Bearer grant-"

func (p *PDS) PutForeign(spaceType, collection, rkey string, record map[string]any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.foreign == nil {
		p.foreign = map[string]map[string]storedRecord{}
	}
	if p.foreign[spaceType] == nil {
		p.foreign[spaceType] = map[string]storedRecord{}
	}
	p.rev++
	p.foreign[spaceType][collection+"/"+rkey] = storedRecord{cid: "bafyforeign" + rkey, value: record}
}

func (p *PDS) LackSpacesLikeAnOlderHost() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.noSpaceService = true
}

func (p *PDS) LackKEMKey() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.noKEMKey = true
}

func (p *PDS) ProxySpaceMethodsLikeAnOlderHost() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.proxiedSpaces = true
}

func (p *PDS) serveForeignSpace(w http.ResponseWriter, r *http.Request, method, spaceType string) {
	if !strings.HasPrefix(r.Header.Get("Authorization"), grantToken) {
		failWith(w, http.StatusForbidden, "ScopeMissingError", `Missing required scope "space:`+spaceType+`?authority=did:plc:authority&skey=self&action=read_self"`)
		return
	}
	if method != "com.atproto.space.listRecords" {
		fail(w, http.StatusBadRequest, "InvalidRequest")
		return
	}
	query := r.URL.Query()
	records := []map[string]any{}
	for _, key := range slices.Sorted(maps.Keys(p.foreign[spaceType])) {
		collection, rkey, _ := strings.Cut(key, "/")
		if collection == query.Get("collection") {
			record := p.foreign[spaceType][key]
			records = append(records, map[string]any{"collection": collection, "rkey": rkey, "cid": record.cid, "value": record.value})
		}
	}
	reply(w, map[string]any{"records": records})
}

func spaceTypeOf(space string) string {
	parts := strings.Split(strings.TrimPrefix(space, "at:space/"), "/")
	if len(parts) < 2 {
		return ""
	}
	return parts[1]
}

func (p *PDS) SupportSpaces() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.spaces = true
}

func (p *PDS) BreakSpaceMethod(method string, broken bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.spaces = true
	if p.brokenSpaces == nil {
		p.brokenSpaces = map[string]bool{}
	}
	p.brokenSpaces[method] = broken
}

func (p *PDS) KeepPrivate() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.spaces, p.private = true, true
	if p.space == nil {
		p.space = &spaceState{records: map[string]map[string]storedRecord{}}
	}
}

func (p *PDS) DenySpaces() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.spaces, p.spaceDenied = true, true
}

func (p *PDS) SpaceCreations() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.spaceCreations
}

func (p *PDS) HasSpace() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.space != nil
}

func (p *PDS) SpaceRecords(collection string) map[string]map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := map[string]map[string]any{}
	if p.space != nil {
		for rkey, record := range p.space.records[collection] {
			out[rkey] = record.value
		}
	}
	return out
}

func (p *PDS) PutSpace(collection, rkey string, record map[string]any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.space == nil {
		p.space = &spaceState{records: map[string]map[string]storedRecord{}}
	}
	p.rev++
	p.space.writes++
	p.setSpace(collection, rkey, record)
}

func (p *PDS) RefuseCommitsAfter(commits, status int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.refuseAfter, p.refuseStatus = commits, status
}

func (p *PDS) refused(w http.ResponseWriter) bool {
	if p.refuseStatus == 0 {
		return false
	}
	if p.refuseAfter > 0 {
		p.refuseAfter--
		return false
	}
	name := "InternalServerError"
	switch p.refuseStatus {
	case http.StatusTooManyRequests:
		name = "RateLimitExceeded"
	case http.StatusForbidden:
		name = "ScopeMissingError"
	}
	fail(w, p.refuseStatus, name)
	return true
}

func keptPrivate(collection string) bool {
	return collection == lexicon.Subscription || collection == lexicon.Save
}

func (p *PDS) serveSpace(w http.ResponseWriter, r *http.Request, method string) {
	if spaceType := spaceTypeOf(r.URL.Query().Get("space")); spaceType != "" && spaceType != lexicon.Personal {
		p.serveForeignSpace(w, r, method, spaceType)
		return
	}
	if p.spaceDenied {
		fail(w, http.StatusForbidden, "ScopeMissingError")
		return
	}
	if p.brokenSpaces[method] {
		failWith(w, http.StatusBadGateway, "UpstreamFailure", "Upstream Failure")
		return
	}
	query := r.URL.Query()
	if method == "com.atproto.space.createSpace" {
		var body struct {
			SpaceType string `json:"spaceType"`
			Skey      string `json:"skey"`
		}
		if json.UnmarshalRead(r.Body, &body) != nil || body.SpaceType != lexicon.Personal || body.Skey != "self" {
			fail(w, http.StatusBadRequest, "InvalidRequest")
			return
		}
		if p.space != nil {
			fail(w, http.StatusBadRequest, "SpaceAlreadyExists")
			return
		}
		p.space = &spaceState{records: map[string]map[string]storedRecord{}}
		p.spaceCreations++
		reply(w, map[string]string{"space": "at:space/did:plc:authority/" + body.SpaceType + "/" + body.Skey})
		return
	}
	if p.space == nil {
		fail(w, http.StatusBadRequest, "SpaceNotFound")
		return
	}
	switch method {
	case "com.atproto.space.getSpace":
		reply(w, map[string]any{"space": query.Get("space"), "policy": map[string]string{"$type": "com.atproto.personalspace.policy"}})
	case "com.atproto.space.getLatestCommit":
		if p.space.writes == 0 {
			fail(w, http.StatusBadRequest, "RepoNotFound")
			return
		}
		reply(w, map[string]any{"commit": map[string]any{"ver": 1, "repo": query.Get("repo"), "space": query.Get("space"), "rev": "3rev" + strconv.Itoa(p.space.writes)}})
	case "com.atproto.space.getRecord":
		record, ok := p.space.records[query.Get("collection")][query.Get("rkey")]
		if !ok {
			fail(w, http.StatusBadRequest, "RecordNotFound")
			return
		}
		reply(w, map[string]any{"uri": query.Get("space") + "/" + query.Get("repo") + "/" + query.Get("collection") + "/" + query.Get("rkey"), "cid": record.cid, "value": record.value})
	case "com.atproto.space.listRecords":
		p.listSpaceRecords(w, query)
	case "com.atproto.space.createRecord", "com.atproto.space.putRecord", "com.atproto.space.deleteRecord", "com.atproto.space.applyWrites":
		p.commitSpace(w, r, method)
	default:
		fail(w, http.StatusNotImplemented, "MethodNotImplemented")
	}
}

func (p *PDS) spaceURI(did string) string {
	return "at:space/" + did + "/" + lexicon.Personal + "/self"
}

func (p *PDS) listSpaceRecords(w http.ResponseWriter, query url.Values) {
	collection := query.Get("collection")
	records := []map[string]any{}
	for _, rkey := range slices.Sorted(maps.Keys(p.space.records[collection])) {
		record := p.space.records[collection][rkey]
		records = append(records, map[string]any{"collection": collection, "rkey": rkey, "cid": record.cid, "value": record.value})
	}
	reply(w, map[string]any{"records": records})
}

func (p *PDS) commitSpace(w http.ResponseWriter, r *http.Request, method string) {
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
	if p.failCommits {
		fail(w, http.StatusInternalServerError, "InternalServerError")
		return
	}
	for _, write := range commit.Writes {
		_, exists := p.space.records[write.Collection][write.Rkey]
		switch {
		case write.Action == "create" && exists:
			fail(w, http.StatusBadRequest, "RecordAlreadyExists")
			return
		case (write.Action == "update" || write.Action == "delete") && !exists && method == "com.atproto.space.applyWrites":
			fail(w, http.StatusBadRequest, "RecordNotFound")
			return
		}
	}
	p.rev++
	p.space.writes++
	space := p.spaceURI(body.Repo)
	results := make([]map[string]string, 0, len(commit.Writes))
	for _, write := range commit.Writes {
		uri := space + "/" + body.Repo + "/" + write.Collection + "/" + write.Rkey
		if write.Action == "delete" {
			delete(p.space.records[write.Collection], write.Rkey)
			results = append(results, map[string]string{"$type": "com.atproto.space.applyWrites#deleteResult"})
			continue
		}
		cid := p.setSpace(write.Collection, write.Rkey, write.Record)
		results = append(results, map[string]string{"$type": "com.atproto.space.applyWrites#" + write.Action + "Result", "uri": uri, "cid": cid})
	}
	switch method {
	case "com.atproto.space.applyWrites":
		reply(w, map[string]any{"results": results})
	case "com.atproto.space.deleteRecord":
		reply(w, map[string]any{})
	default:
		reply(w, map[string]string{"uri": results[0]["uri"], "cid": results[0]["cid"]})
	}
}

func (p *PDS) setSpace(collection, rkey string, record map[string]any) string {
	if p.space.records[collection] == nil {
		p.space.records[collection] = map[string]storedRecord{}
	}
	cid := "bafyspace" + rkey + strconv.Itoa(p.rev)
	p.space.records[collection][rkey] = storedRecord{cid: cid, value: record}
	return cid
}

func isSpaceMethod(method string) bool {
	return strings.HasPrefix(method, "com.atproto.space.")
}
