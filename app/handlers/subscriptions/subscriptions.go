package subscriptions

import (
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/atsession"
	"app/models"
	"app/pds"
)

func repo(r *web.Request) pds.Repo {
	return pds.Gate{Repo: pds.ReaderRepo{Reader: models.CurrentUser(r)}}
}

type subscribe struct {
	FeedURL     string    `json:"feedUrl"`
	Publication string    `json:"publication"`
	Title       string    `json:"title"`
	SiteURL     string    `json:"siteUrl"`
	Primary     bool      `json:"primary"`
	Tags        []*string `json:"tags"`
}

func (f *subscribe) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.FeedURL, rule.When(f.Publication == "", rule.Required.Message("Feed URL is required")), rule.Max(2048)),
		rule.Field(&f.Publication, rule.When(f.FeedURL != "", rule.Prohibited.Message("feedUrl and publication are mutually exclusive"))),
		rule.Field(&f.SiteURL, rule.Max(2048)),
	)
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[subscribe]()
	if err != nil {
		return web.Fail(err)
	}
	subscribed, err := actions.Subscribe(r, models.CurrentUser(r), atsession.From(r), repo(r), actions.NewSubscription{
		FeedURL:     form.FeedURL,
		Publication: form.Publication,
		Title:       form.Title,
		SiteURL:     form.SiteURL,
		Primary:     form.Primary,
		Tags:        present(form.Tags),
	})
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "subscribed", subscribed)
	return web.Back()
}

type edit struct {
	Title   validation.Sometimes[*string]   `json:"title"`
	Primary validation.Sometimes[bool]      `json:"primary"`
	Tags    validation.Sometimes[[]*string] `json:"tags"`
	FeedURL validation.Sometimes[*string]   `json:"feedUrl"`
}

func (f *edit) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.FeedURL, rule.Max(2048)))
}

func Update(r *web.Request) *web.Response {
	form, err := r.Validate[edit]()
	if err != nil {
		return web.Fail(err)
	}
	var change actions.SubscriptionChange
	if title, ok := form.Title.Get(); ok {
		change.Title = new(deref(title))
	}
	if primary, ok := form.Primary.Get(); ok {
		change.Primary = &primary
	}
	if tags, ok := form.Tags.Get(); ok {
		change.Tags = new(present(tags))
	}
	if feedURL, ok := form.FeedURL.Get(); ok {
		change.FeedURL = new(deref(feedURL))
	}
	if _, err := actions.EditSubscription(r, models.CurrentUser(r), atsession.From(r), repo(r), r.PathValue("rkey"), change); err != nil {
		return web.Fail(err)
	}
	return web.Back()
}

func Destroy(r *web.Request) *web.Response {
	if err := actions.Unsubscribe(r, models.CurrentUser(r), atsession.From(r), repo(r), r.PathValue("rkey")); err != nil {
		return web.Fail(err)
	}
	return web.Back()
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func present(values []*string) []string {
	out := []string{}
	for _, value := range values {
		if value != nil {
			out = append(out, *value)
		}
	}
	return out
}
