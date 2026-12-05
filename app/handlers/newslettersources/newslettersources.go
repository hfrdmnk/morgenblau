package newslettersources

import (
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/newsletters"
)

type entry struct {
	ID          string    `json:"id"`
	EntrySlug   string    `json:"entrySlug"`
	Title       *string   `json:"title"`
	ContentType string    `json:"contentType"`
	PublishedAt time.Time `json:"publishedAt"`
}

func Index(r *web.Request) *web.Response {
	groups, err := newsletters.ListSources(r, models.CurrentUser(r).ID)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(groups)
}

func Show(r *web.Request) *web.Response {
	userID, id := models.CurrentUser(r).ID, r.PathValue("id")
	source, err := newsletters.FindSource(r, userID, id)
	if err != nil {
		return web.Fail(err)
	}
	issues, err := newsletters.SourceEntries(r, userID, id)
	if err != nil {
		return web.Fail(err)
	}
	entries := make([]entry, 0, len(issues))
	for _, issue := range issues {
		entries = append(entries, entry{ID: issue.ID, EntrySlug: issue.EntrySlug, Title: issue.Title, ContentType: issue.ContentType, PublishedAt: issue.PublishedAt})
	}
	return inertia.Render("Sources/Newsletter", inertia.Props{"id": id, "source": source, "entries": entries}).
		WithHeader("Cache-Control", "private, no-store")
}

type UpdateSource struct {
	Title   validation.Sometimes[string]   `json:"title"`
	Primary validation.Sometimes[bool]     `json:"primary"`
	Tags    validation.Sometimes[[]string] `json:"tags"`
}

func (f *UpdateSource) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Title, rule.Required),
		rule.Field(&f.Tags, rule.Max(newsletters.MaxSaveTags), rule.Each(rule.Required, rule.Max(newsletters.MaxTagLength))),
	)
}

func Update(r *web.Request) *web.Response {
	form, err := r.Validate[UpdateSource]()
	if err != nil {
		return web.Fail(err)
	}
	var patch newsletters.SourcePatch
	if title, ok := form.Title.Get(); ok {
		patch.Title = &title
	}
	if primary, ok := form.Primary.Get(); ok {
		patch.Primary = &primary
	}
	if tags, ok := form.Tags.Get(); ok {
		patch.Tags = &tags
	}
	if _, err := newsletters.UpdateSource(r, models.CurrentUser(r).ID, r.PathValue("id"), patch); err != nil {
		return web.Fail(err)
	}
	return web.Back()
}

func Destroy(r *web.Request) *web.Response {
	if err := newsletters.DeleteSource(r, models.CurrentUser(r).ID, r.PathValue("id")); err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("sources.index")
}
