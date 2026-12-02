package webfeeds_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func sitesFile(t *testing.T, sites string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sites.json")
	if err := os.WriteFile(path, []byte(sites), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestWebfeedEvalPrintsOneResultPerSiteAsJSON(t *testing.T) {
	client := newClient(t)
	path := sitesFile(t, `[{"id":"local","listing_url":"http://127.0.0.1:1/blog"}]`)

	res := client.CommandArgs([]string{"webfeed:eval", "-concurrency", "1", "-timeout", "5s", path}).AssertSuccessful()
	var got struct {
		Results []struct {
			ID         string            `json:"id"`
			ListingURL string            `json:"listing_url"`
			Mode       string            `json:"mode"`
			Health     string            `json:"health"`
			Items      []json.RawMessage `json:"items"`
			Error      string            `json:"error"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(res.Stdout), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, res.Stdout)
	}
	if len(got.Results) != 1 {
		t.Fatalf("results = %+v", got.Results)
	}
	if r := got.Results[0]; r.ID != "local" || r.Mode != "none" || r.Health != "failed" || r.Items == nil || r.Error == "" {
		t.Errorf("result = %+v, want the guarded client to refuse a loopback listing", r)
	}
}

func TestWebfeedEvalRejectsBadCommandLines(t *testing.T) {
	client := newClient(t)
	path := sitesFile(t, `[]`)

	client.Command("webfeed:eval").AssertExitCode(2)
	client.CommandArgs([]string{"webfeed:eval", path, path}).AssertExitCode(2)
	client.CommandArgs([]string{"webfeed:eval", "-judge", "sonnet", path}).AssertExitCode(2).AssertErrorOutputContains(`-judge "sonnet": use off or haiku`)
	client.CommandArgs([]string{"webfeed:eval", "-concurrency", "0", path}).AssertExitCode(2).AssertErrorOutputContains("-concurrency must be at least 1")
	client.CommandArgs([]string{"webfeed:eval", filepath.Join(t.TempDir(), "absent.json")}).AssertExitCode(1)
}

func TestWebfeedEvalOfNoSitesPrintsAnEmptyList(t *testing.T) {
	client := newClient(t)

	client.CommandArgs([]string{"webfeed:eval", sitesFile(t, `[]`)}).AssertSuccessful().AssertOutputContains("{\n \"results\": []\n}\n")
}
