package followinglists

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/bluesky-social/indigo/atproto/syntax"
	laravel "go.laravel.com"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
	"app/opml"
)

const (
	JSON = "json"
	OPML = "opml"
)

var publicKinds = []string{actions.PublicKindRSS, actions.PublicKindYouTube, actions.KindStandard}

type envelope struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type list struct {
	DID     string                 `json:"did"`
	Sources []actions.PublicSource `json:"sources"`
}

func Show(format string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		allowAnyOrigin(w.Header())
		did, err := syntax.ParseDID(r.PathValue("did"))
		if err != nil {
			writeJSON(w, http.StatusNotFound, envelope{"not_found", "not found"})
			return
		}
		sources, published, err := actions.PublishedSources(r.Context(), did.String())
		if err != nil {
			laravel.Report(r.Context(), fmt.Errorf("public following: list sources of %s: %w", did, err))
			writeJSON(w, http.StatusInternalServerError, envelope{"internal_error", "internal error"})
			return
		}
		if !published {
			writeJSON(w, http.StatusNotFound, envelope{"not_found", "not found"})
			return
		}
		keep, folders, problem := filter(r.URL.Query(), format)
		if problem != "" {
			writeJSON(w, http.StatusBadRequest, envelope{"invalid_request", problem})
			return
		}
		kept := []actions.PublicSource{}
		for _, s := range sources {
			if keep(s) {
				kept = append(kept, s)
			}
		}
		w.Header().Set("Cache-Control", "public, max-age=300")
		if format == JSON {
			writeJSON(w, http.StatusOK, list{DID: did.String(), Sources: kept})
			return
		}
		document, err := opml.Encode("Following on Morgenblau", actions.PublicOutlines(kept), folders)
		if err != nil {
			laravel.Report(r.Context(), fmt.Errorf("public following: encode OPML for %s: %w", did, err))
			writeJSON(w, http.StatusInternalServerError, envelope{"internal_error", "Could not create the OPML file"})
			return
		}
		w.Header().Set("Content-Type", "text/x-opml; charset=utf-8")
		_, _ = w.Write([]byte(document))
	}
}

func Preflight(w http.ResponseWriter, _ *http.Request) {
	allowAnyOrigin(w.Header())
	w.WriteHeader(http.StatusNoContent)
}

type setting struct {
	Enabled *bool `json:"enabled"`
}

func (f *setting) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Enabled, rule.Required))
}

func Update(r *web.Request) *web.Response {
	form, err := r.Validate[setting]()
	if err != nil {
		return web.Fail(err)
	}
	if err := actions.SetPublicFollowing(r, models.CurrentUser(r), *form.Enabled); err != nil {
		return web.Fail(err)
	}
	return web.Back()
}

func filter(q url.Values, format string) (keep func(actions.PublicSource) bool, folders bool, problem string) {
	onlyTags, skipTags := values(q, "tag"), values(q, "excludeTag")
	onlyKinds, skipKinds := values(q, "kind"), values(q, "excludeKind")
	for _, kind := range append(slices.Clone(onlyKinds), skipKinds...) {
		if !slices.Contains(publicKinds, kind) {
			return nil, false, "kind must be one of " + strings.Join(publicKinds, ", ")
		}
	}
	primary := q.Get("primary")
	if primary != "" && primary != "true" {
		return nil, false, "primary must be true"
	}
	folders = true
	if format == OPML {
		switch q.Get("folders") {
		case "", "tags":
		case "none":
			folders = false
		default:
			return nil, false, "folders must be tags or none"
		}
	}
	hasTag := func(s actions.PublicSource, want []string) bool {
		return slices.ContainsFunc(s.Tags, func(tag string) bool { return slices.Contains(want, strings.ToLower(tag)) })
	}
	return func(s actions.PublicSource) bool {
		return (len(onlyTags) == 0 || hasTag(s, onlyTags)) && !hasTag(s, skipTags) &&
			(len(onlyKinds) == 0 || slices.Contains(onlyKinds, s.Kind)) && !slices.Contains(skipKinds, s.Kind) &&
			(primary == "" || s.Primary)
	}, folders, ""
}

func values(q url.Values, name string) []string {
	var out []string
	for _, value := range q[name] {
		for part := range strings.SplitSeq(value, ",") {
			if part = strings.ToLower(strings.TrimSpace(part)); part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}

func allowAnyOrigin(h http.Header) {
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS, PATCH")
	h.Set("Access-Control-Allow-Headers", "Accept, Authorization, Content-Type, X-CSRF-Token")
	h.Set("Access-Control-Allow-Credentials", "false")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
