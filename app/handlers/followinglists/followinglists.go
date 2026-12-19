package followinglists

import (
	"bytes"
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

func Show(format string) web.Handler {
	return func(r *web.Request) *web.Response {
		did, err := syntax.ParseDID(r.PathValue("did"))
		if err != nil {
			return jsonDocument(http.StatusNotFound, envelope{"not_found", "not found"})
		}
		sources, published, err := actions.PublishedSources(r, did.String())
		if err != nil {
			laravel.Report(r, fmt.Errorf("public following: list sources of %s: %w", did, err))
			return jsonDocument(http.StatusInternalServerError, envelope{"internal_error", "internal error"})
		}
		if !published {
			return jsonDocument(http.StatusNotFound, envelope{"not_found", "not found"})
		}
		query := r.URL.Query()
		recommended := func(actions.PublicSource) bool { return true }
		if query.Get("recommended") == "true" {
			if recommended, err = actions.IsRecommendedBy(r, did.String()); err != nil {
				laravel.Report(r, fmt.Errorf("public following: recommendations of %s: %w", did, err))
				return jsonDocument(http.StatusInternalServerError, envelope{"internal_error", "internal error"})
			}
		}
		keep, folders, problem := filter(query, format, recommended)
		if problem != "" {
			return jsonDocument(http.StatusBadRequest, envelope{"invalid_request", problem})
		}
		kept := []actions.PublicSource{}
		for _, s := range sources {
			if keep(s) {
				kept = append(kept, s)
			}
		}
		if format == JSON {
			return cached(jsonDocument(http.StatusOK, list{DID: did.String(), Sources: kept}))
		}
		document, err := opml.Encode("Following on Morgenblau", actions.PublicOutlines(kept), folders)
		if err != nil {
			laravel.Report(r, fmt.Errorf("public following: encode OPML for %s: %w", did, err))
			return cached(jsonDocument(http.StatusInternalServerError, envelope{"internal_error", "Could not create the OPML file"}))
		}
		return cached(web.Text(document).WithHeader("Content-Type", "text/x-opml; charset=utf-8"))
	}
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

func filter(q url.Values, format string, recommended func(actions.PublicSource) bool) (keep func(actions.PublicSource) bool, folders bool, problem string) {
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
	if value := q.Get("recommended"); value != "" && value != "true" {
		return nil, false, "recommended must be true"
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
			(primary == "" || s.Primary) && recommended(s)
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

func cached(res *web.Response) *web.Response {
	return res.WithHeader("Cache-Control", "public, max-age=300")
}

func jsonDocument(status int, v any) *web.Response {
	var body bytes.Buffer
	if err := json.NewEncoder(&body).Encode(v); err != nil {
		return web.Fail(err)
	}
	return web.Text(body.String()).WithHeader("Content-Type", "application/json").WithStatus(status)
}
