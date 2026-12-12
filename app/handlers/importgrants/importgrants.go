package importgrants

import (
	"log/slog"
	"net/http"
	"slices"

	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/atsession"
	"app/models"
	"app/oauth/scopes"
	"app/services"
)

const sessionKey = "import_grant"

type pending struct {
	Provider string `json:"provider"`
	State    string `json:"state"`
}

type list struct {
	Provider string `json:"provider"`
}

func (f *list) Rules() validation.Rules {
	const choose = "Choose Skyreader or Glean"
	return validation.For(f, rule.Field(&f.Provider,
		rule.Required.Message(choose),
		rule.In("skyreader", "glean").Message(choose),
	))
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[list]()
	if err != nil {
		return web.Fail(err)
	}
	reader := models.CurrentUser(r)
	authorize, state, err := services.From(r).ImportGrants.Start(r, syntax.DID(reader.DID), scopes.ImportLists[form.Provider].ReadScope())
	if err != nil {
		slog.WarnContext(r, "import grant: start failed; importing the public list", "provider", form.Provider, "err", err)
		return planned(r, form.Provider, nil, err)
	}
	r.Session().Put(sessionKey, pending{Provider: form.Provider, State: state})
	return inertia.Location(authorize)
}

func Returning(r *web.Request) bool {
	state := r.URL.Query().Get("state")
	if grant, ok := r.Session().Value[pending](sessionKey); ok && grant.State != "" && grant.State == state {
		return true
	}
	request, err := services.From(r).SessionStore.GetAuthRequestInfo(r, state)
	return err == nil && slices.ContainsFunc(request.Scopes, isImportScope)
}

func isImportScope(scope string) bool {
	for _, list := range scopes.ImportLists {
		if list.ReadScope() == scope {
			return true
		}
	}
	return false
}

type failure struct {
	Provider string `json:"provider"`
	Message  string `json:"message"`
}

func Show(r *web.Request) *web.Response {
	grant, ok := r.Session().Pull[pending](sessionKey)
	if !ok || grant.State != r.URL.Query().Get("state") {
		return backToImport()
	}
	readable, revoke, grantErr := services.From(r).ImportGrants.Finish(r, r.URL.Query())
	if grantErr == nil {
		defer revoke(r)
	}
	return planned(r, grant.Provider, readable, grantErr)
}

func planned(r *web.Request, provider string, readable *atsession.Session, grantErr error) *web.Response {
	plan, err := actions.PrepareGrantedImport(r, atsession.From(r), readable, provider, grantErr)
	if err != nil {
		inertia.Flash(r, "importFailure", failure{Provider: provider, Message: err.Error()})
		return backToImport()
	}
	inertia.Flash(r, "importPlan", plan)
	return backToImport()
}

func backToImport() *web.Response {
	return web.Redirect("/settings/import").WithStatus(http.StatusSeeOther)
}
