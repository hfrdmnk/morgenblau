package fakeweb

import (
	"flag"
	"testing"

	"pgregory.net/rapid"
)

var repeatable = map[string]string{"rapid.seed": "1", "rapid.nofailfile": "true"}

func Check(t *testing.T, sites string, prop func(*rapid.T)) {
	t.Helper()
	defaults := map[string]string{"rapid.checks": sites}
	for name, value := range repeatable {
		defaults[name] = value
	}
	chosen := map[string]bool{}
	flag.Visit(func(f *flag.Flag) { chosen[f.Name] = true })
	for name, value := range defaults {
		if chosen[name] {
			continue
		}
		f := flag.Lookup(name)
		before := f.Value.String()
		if err := f.Value.Set(value); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Value.Set(before) })
	}
	rapid.Check(t, prop)
}
