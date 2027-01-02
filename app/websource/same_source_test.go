package websource

import (
	"testing"
	"time"

	"go.laravel.com/db"
	"pgregory.net/rapid"

	"app/fakeweb"
	"app/webfeed"
)

func generatorFor(t *rapid.T, env *testEnv, site fakeweb.Site) *Service {
	t.Helper()
	if _, err := db.Table("web_sources").Delete(env.ctx); err != nil {
		t.Fatal(err)
	}
	return NewService(NewWebfeedGenerator(webfeed.Options{Client: site.Client()}),
		Config{PublicBaseURL: testBase, PollInterval: 30 * time.Minute, ModelDailyUSD: 1, GenerationsPerHour: 1 << 30})
}

func generatedID(t *rapid.T, env *testEnv, service *Service, reader int64, input string) string {
	t.Helper()
	made, err := service.Create(env.ctx, reader, input, "")
	if err != nil {
		t.Fatalf("Create(%s): %v", input, err)
	}
	return made.Source.ID
}

func TestEveryWayToNameABlogSharesOneGeneratedFeed(t *testing.T) {
	env := newTestEnv(t)
	reader := env.uid(testDID)
	fakeweb.Check(t, "150", func(t *rapid.T) {
		site := fakeweb.SiteOnOneDomain().Draw(t, "site")
		service := generatorFor(t, env, site)
		inputs := rapid.Permutation(site.PageInputs()).Draw(t, "inputs")[:4]
		first := generatedID(t, env, service, reader, inputs[0])
		for _, input := range inputs[1:] {
			if again := generatedID(t, env, service, reader, input); again != first {
				t.Fatalf("%s made source %s, but %s made %s", input, again, inputs[0], first)
			}
		}
		source, err := findSource(env.ctx, first)
		if err != nil {
			t.Fatal(err)
		}
		if source.ListingKey != keyOf(t, site.ListingURL()) || Health(source.Health) != HealthOK {
			t.Fatalf("source reads %s with health %s, want a healthy feed of %s", source.ListingURL, source.Health, site.ListingURL())
		}
	})
}

func TestTwoBlogsOnOneDomainGetTwoGeneratedFeeds(t *testing.T) {
	env := newTestEnv(t)
	reader := env.uid(testDID)
	fakeweb.Check(t, "100", func(t *rapid.T) {
		site := fakeweb.WithSecondBlog(fakeweb.SiteOnOneDomain()).Draw(t, "site")
		service := generatorFor(t, env, site)
		input := rapid.SampledFrom(site.PageInputs()).Draw(t, "input for the first blog")
		other := rapid.SampledFrom(site.SecondBlogInputs()).Draw(t, "input for the second blog")
		first, second := generatedID(t, env, service, reader, input), generatedID(t, env, service, reader, other)
		if first == second {
			t.Fatalf("%s and %s share source %s, want two", input, other, first)
		}
	})
}

func keyOf(t *rapid.T, raw string) string {
	t.Helper()
	u, err := parseHTTPURL(raw)
	if err != nil {
		t.Fatal(err)
	}
	return listingKey(u)
}
