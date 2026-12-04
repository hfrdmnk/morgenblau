package feature_test

import (
	"testing"

	"app/tests"
)

func TestAboutNamesTheFetcherContactForGuests(t *testing.T) {
	client := tests.New(t)

	client.Get("/about").
		AssertOK().
		AssertHeader("Content-Type", "text/html; charset=utf-8").
		AssertSee("<title>About Morgenblau</title>").
		AssertSee("<h1>Morgenblau</h1>").
		AssertSee(`<a href="mailto:bot@morgen.blue">bot@morgen.blue</a>`)
}
