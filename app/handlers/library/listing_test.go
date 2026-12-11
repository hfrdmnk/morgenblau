package library

import (
	"slices"
	"testing"

	"app/actions"
)

func rkeys(saves []actions.LibrarySave) []string {
	var out []string
	for _, save := range saves {
		out = append(out, save.Rkey)
	}
	return out
}

func TestSearchMatchesEveryWordInTheTitleSourceHostOrTags(t *testing.T) {
	journal := "Example Travel Journal"
	zurich := actions.LibrarySave{
		Rkey: "z", ItemURL: "https://www.notes.example.com/zurich", Title: "Grüße aus Zürich",
		Tags: []string{"Design-notes", "travel"}, Source: &actions.SaveSource{Title: &journal},
	}
	designed := zurich
	designed.Rkey, designed.Title, designed.Tags = "d", "Why design matters", []string{"design"}
	untagged := designed
	untagged.Rkey, untagged.Tags = "u", nil
	saves := []actions.LibrarySave{zurich, designed, untagged}

	for query, want := range map[string][]string{
		"GRÜßE AUS":      {"z"},
		"zurich journal": {"z"},
		"zurich weekly":  nil,
		"notes.example":  {"z", "d", "u"},
		"  ":             {"z", "d", "u"},
		"#design":        {"d"},
		"#TRAVEL zürich": {"z"},
		"#":              {"z", "d", "u"},
	} {
		if got := rkeys(Listing{Sort: "time", Query: query}.Apply(saves)); !slices.Equal(got, want) {
			t.Errorf("%q found %v, want %v", query, got, want)
		}
	}
}

func TestATagCanTakeInFollowingWordsOrHoldAWordStartingWithHash(t *testing.T) {
	saves := []actions.LibrarySave{
		{Rkey: "advice", Title: "Advice", Tags: []string{"Life  advice"}},
		{Rkey: "life", Title: "Advice for life", Tags: []string{"life"}},
		{Rkey: "issue", Title: "One", Tags: []string{"Issue #5"}},
		{Rkey: "split", Title: "Two", Tags: []string{"issue", "5"}},
	}
	for query, want := range map[string][]string{
		"#life advice": {"advice"},
		"#Life Advice": {"advice"},
		"advice #life": {"life"},
		"#life":        {"life"},
		"#issue #5":    {"issue"},
		"#5 #issue":    {"split"},
	} {
		if got := rkeys(Listing{Sort: "time", Query: query}.Apply(saves)); !slices.Equal(got, want) {
			t.Errorf("%q found %v, want %v", query, got, want)
		}
	}
}

func TestSortingBySiteFallsBackToTheHostAndKeepsEachSiteNewestFirst(t *testing.T) {
	saves := []actions.LibrarySave{
		{Rkey: "b-new", ItemURL: "https://b.example.com/1"},
		{Rkey: "a-new", ItemURL: "https://www.A.example.com/1"},
		{Rkey: "letter", Kind: "newsletter"},
		{Rkey: "b-old", ItemURL: "https://b.example.com/2"},
	}
	if got := rkeys(Listing{Sort: "site"}.Apply(saves)); !slices.Equal(got, []string{"a-new", "b-new", "b-old", "letter"}) {
		t.Errorf("by site = %v", got)
	}
}
