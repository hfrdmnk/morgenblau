package actions

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestFrequencyBucket(t *testing.T) {
	now := time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC)
	aYearAgo := now.AddDate(-1, 0, 0)
	young := now.AddDate(0, 0, -10)

	cases := []struct {
		name              string
		first             *time.Time
		c7, c28, c56, c84 int64
		want              string
	}{
		{"no posts at all", nil, 0, 0, 0, 0, "noPosts"},
		{"cadence wins over recency", &young, 99, 99, 99, 99, "daily"},
		{"new is fallback when no cadence fires", &young, 0, 0, 0, 0, "new"},
		{"new is fallback when below all thresholds", &young, 0, 0, 0, 1, "new"},
		{"daily ≥5/7d", &aYearAgo, 5, 5, 5, 5, "daily"},
		{"weekly ≥3/28d", &aYearAgo, 0, 3, 3, 3, "weekly"},
		{"biweekly ≥3/56d", &aYearAgo, 0, 0, 3, 3, "biweekly"},
		{"monthly ≥2/84d", &aYearAgo, 0, 0, 0, 2, "monthly"},
		{"irregular below every threshold", &aYearAgo, 0, 0, 0, 1, "irregular"},
		{"highest-cadence bucket wins", &aYearAgo, 5, 1, 1, 1, "daily"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := frequencyBucket(c.first, c.c7, c.c28, c.c56, c.c84, now); got != c.want {
				t.Errorf("frequencyBucket = %q, want %q", got, c.want)
			}
		})
	}
}

func TestNormalizeTags(t *testing.T) {
	if got := normalizeTags([]string{" a ", "A", "", "  ", "b", "B", strings.Repeat("é", 65), "c"}); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Errorf("normalizeTags = %v, want [a b c]", got)
	}
	many := make([]string, 0, 15)
	for i := range 15 {
		many = append(many, string(rune('a'+i)))
	}
	if n := len(normalizeTags(many)); n != 10 {
		t.Errorf("cap: len = %d, want 10", n)
	}
	if got := normalizeTags(nil); got == nil || len(got) != 0 {
		t.Errorf("nil input = %#v, want an empty list", got)
	}
}

func TestSiblingKeyKeepsThePathSoPublicationsSharingAHostStayApart(t *testing.T) {
	if one, two := siblingKey("https://publications.example.com/one"), siblingKey("https://publications.example.com/two"); one == two {
		t.Errorf("siblingKey = %q for both publications, want them apart: hosts like leaflet.pub serve many publications, one per path", one)
	}
	if got, want := siblingKey("https://WWW.Example.com/blog/"), siblingKey("https://example.com/blog"); got != want {
		t.Errorf("siblingKey = %q, want %q: case, www. and a trailing slash do not make another site", got, want)
	}
}
