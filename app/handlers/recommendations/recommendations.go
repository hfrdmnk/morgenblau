package recommendations

import (
	"fmt"
	"net/http"

	"github.com/bluesky-social/indigo/atproto/syntax"
	laravel "go.laravel.com"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/atsession"
	"app/handlers/avatars"
	"app/models"
	"app/opml"
	"app/pds"
)

type edit struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Sources     []string `json:"sources"`
}

func (e *edit) Rules() validation.Rules {
	return validation.For(e,
		rule.Field(&e.Name, rule.Max(64)),
		rule.Field(&e.Description, rule.Max(300)),
		rule.Field(&e.Sources, rule.Present, rule.Max(25)),
	)
}

func Path(did string) string {
	return "/user/" + did + "/recommendations"
}

func Show(r *web.Request) *web.Response {
	did, err := syntax.ParseDID(r.PathValue("did"))
	if err != nil {
		return redirectHandle(r)
	}
	found, err := actions.PublishedRecommendations(r, did.String(), models.CurrentUser(r))
	if err != nil {
		return web.Fail(err)
	}
	if found == nil {
		return web.Abort(http.StatusNotFound)
	}
	return inertia.Render("Recommendations/Show", inertia.Props{"did": did.String(), "recommendations": found}).
		WithHeader("Link", fmt.Sprintf(`<%s.opml>; rel="blogroll"; type="text/x-opml"`, Path(did.String())))
}

func Update(r *web.Request) *web.Response {
	form, err := r.Validate[edit]()
	if err != nil {
		return web.Fail(err)
	}
	reader := models.CurrentUser(r)
	err = actions.SaveRecommendations(r, reader, atsession.From(r), pds.Gate{Repo: pds.ReaderRepo{Reader: reader}}, actions.RecommendationsEdit{
		Name:        form.Name,
		Description: form.Description,
		Sources:     form.Sources,
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.Back()
}

func OPML(r *web.Request) *web.Response {
	did, err := syntax.ParseDID(r.PathValue("did"))
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	title, sources, ok, err := actions.RecommendationOutlines(r, did.String())
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	document, err := opml.Encode(title, actions.PublicOutlines(sources), false)
	if err != nil {
		laravel.Report(r, fmt.Errorf("recommendations: encode OPML for %s: %w", did, err))
		return web.Fail(err)
	}
	return web.Text(document).
		WithHeader("Content-Type", "text/x-opml; charset=utf-8").
		WithHeader("Content-Disposition", `attachment; filename="recommendations.opml"`).
		WithHeader("Cache-Control", "public, max-age=300")
}

func Avatar(r *web.Request) *web.Response {
	did, err := syntax.ParseDID(r.PathValue("did"))
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	ok, err := actions.HasPublishedRecommendations(r, did.String())
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	return avatars.Show(r)
}

func redirectHandle(r *web.Request) *web.Response {
	handle, err := syntax.ParseHandle(r.PathValue("did"))
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	did, err := actions.PublishedRecommendationsDID(r, handle.Normalize().String())
	if err != nil {
		return web.Fail(err)
	}
	if did == "" {
		return web.Abort(http.StatusNotFound)
	}
	return web.Redirect(Path(did))
}
