package feedfinder

import (
	"context"
	"testing"

	"pgregory.net/rapid"

	"app/fakeweb"
)

func firstFeed(t *rapid.T, site fakeweb.Site, input string) string {
	t.Helper()
	found, err := New(site.Client()).Resolve(context.Background(), input)
	if err != nil {
		t.Fatalf("Resolve(%s): %v", input, err)
	}
	if len(found) == 0 {
		return ""
	}
	return found[0].FeedURL
}

func TestEveryWayToNameABlogFindsItsFeed(t *testing.T) {
	fakeweb.Check(t, "2000", func(t *rapid.T) {
		site := fakeweb.SiteWithFeed().Draw(t, "site")
		input := rapid.SampledFrom(append(site.PageInputs(), site.FeedInputs()...)).Draw(t, "input")
		if got := firstFeed(t, site, input); got != site.FeedURL() {
			t.Fatalf("%s found %q, want %s", input, got, site.FeedURL())
		}
	})
}

func TestTwoBlogsOnOneDomainStayTwoSources(t *testing.T) {
	fakeweb.Check(t, "1000", func(t *rapid.T) {
		site := fakeweb.WithSecondBlog(fakeweb.SiteWithFeed()).Draw(t, "site")
		second := ""
		if site.SecondBlog.HasFeed {
			second = site.SecondFeedURL()
		}
		input := rapid.SampledFrom(site.SecondBlogInputs()).Draw(t, "input for the second blog")
		if got := firstFeed(t, site, input); got != second {
			t.Fatalf("%s found %q, want the second blog's own feed %q", input, got, second)
		}
		input = rapid.SampledFrom(site.PageInputs()).Draw(t, "input for the first blog")
		if got := firstFeed(t, site, input); got != site.FeedURL() {
			t.Fatalf("%s found %q, want %s", input, got, site.FeedURL())
		}
	})
}

func TestABlogWithoutAFeedFindsNothing(t *testing.T) {
	fakeweb.Check(t, "1000", func(t *rapid.T) {
		site := fakeweb.SiteWithoutFeed().Draw(t, "site")
		input := rapid.SampledFrom(site.PageInputs()).Draw(t, "input")
		if got := firstFeed(t, site, input); got != "" {
			t.Fatalf("%s found %s on a site without a feed", input, got)
		}
	})
}
