package commands

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/console"
)

const instance = "http://127.0.0.1:8300"

func TestSlugsAreLowercaseLettersDigitsAndDashes(t *testing.T) {
	for _, slug := range []string{"demo", "sign-in-2", "a", "9-lives"} {
		if err := checkSlug(slug); err != nil {
			t.Errorf("checkSlug(%q) = %v, want nil", slug, err)
		}
	}
	for _, slug := range []string{"", "Demo", "-demo", "de_mo", "de mo", "../demo", "demo/x", "démo"} {
		if err := checkSlug(slug); err == nil || !strings.Contains(err.Error(), "must be lowercase letters, digits and dashes") {
			t.Errorf("checkSlug(%q) = %v, want the slug rule", slug, err)
		}
	}
}

func TestRunHandlesKeepTheFirstLabelShort(t *testing.T) {
	for slug, want := range map[string]string{
		"demo":              "verify-demo.test",
		"sign-in-oauth-123": "verify-sign-in-oau.test",
		"abcdefghij-xyz":    "verify-abcdefghij.test",
	} {
		if got := runHandle(slug); got != want {
			t.Errorf("runHandle(%q) = %q, want %q", slug, got, want)
		}
	}
}

func TestRunDatabasesAreSafeIdentifiersUniqueToTheirRun(t *testing.T) {
	name := databaseName("/runs/2026-12-02-demo-run", "demo-run")
	if !regexp.MustCompile(`^verify_[0-9a-f]{8}_demo_run$`).MatchString(name) {
		t.Errorf("databaseName = %q", name)
	}
	if other := databaseName("/runs/2026-12-03-demo-run", "demo-run"); other == name {
		t.Errorf("two runs of one slug share the database %q", name)
	}
	long := databaseName("/runs/2026-12-02-x", strings.Repeat("long-slug-", 10))
	if len(long) > 63 || !regexp.MustCompile(`^[a-z0-9_]+$`).MatchString(long) {
		t.Errorf("databaseName for a long slug = %q (%d bytes), want a Postgres identifier", long, len(long))
	}
}

func evidenceDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "run"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "escape")); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestTheBrowserGuardRefusesWhatLeavesThePage(t *testing.T) {
	dir := evidenceDir(t)
	for _, args := range [][]string{
		{"run-code", "async page => 1"},
		{"open", "https://example.com"},
		{"open", "//example.com/login"},
		{"goto", "/a b"},
		{"goto", `/a\b`},
		{"screenshot", "--filename=/tmp/out.png"},
		{"screenshot", "--filename=run/private.png"},
		{"screenshot", "--filename=escape/out.png"},
		{"screenshot", "--filename", "../out.png"},
		{"snapshot", "--config=/tmp/config.json"},
		{"open", "--profile", "/tmp/profile", "/login"},
		{"snapshot", "--no-persistent"},
		{"snapshot", "-s=other"},
		{"snapshot", "-s", "other"},
		{"snapshot", "--session", "other"},
		{"snapshot", "-x"},
		{"upload", "../secret.txt"},
		{"upload", "run/state.json"},
		{"install-browser"},
	} {
		_, err := guardBrowser(dir, instance, args)
		exit, ok := errors.AsType[*console.ExitError](err)
		if !ok || exit.Code != 2 || !strings.HasPrefix(exit.Err.Error(), "verify browser refused: ") {
			t.Errorf("guardBrowser(%q) = %v, want a refusal with exit 2", args, err)
		}
	}
}

func TestTheBrowserGuardPointsPathsAtTheRunsInstance(t *testing.T) {
	dir := evidenceDir(t)
	for _, tc := range []struct {
		args    []string
		command string
		want    []string
	}{
		{[]string{"goto", "/login"}, "goto", []string{"goto", instance + "/login"}},
		{[]string{"--headed", "false", "open", "/login"}, "open", []string{"--headed", "false", "open", instance + "/login"}},
		{[]string{"open", "--", "/login"}, "open", []string{"open", "--", instance + "/login"}},
		{[]string{"tab-new", instance + "/sources"}, "tab-new", []string{"tab-new", instance + "/sources"}},
		{[]string{"open", "about:blank"}, "open", []string{"open", "about:blank"}},
		{[]string{"screenshot", "--filename=digest.png"}, "screenshot", []string{"screenshot", "--filename=digest.png"}},
		{[]string{"screenshot", "--filename", "shots/digest.png"}, "screenshot", []string{"screenshot", "--filename", "shots/digest.png"}},
		{[]string{"click", "getByRole('button', { name: 'Log me in' })"}, "click", []string{"click", "getByRole('button', { name: 'Log me in' })"}},
		{[]string{"eval", "() => location.href", "--raw"}, "eval", []string{"eval", "() => location.href", "--raw"}},
		{[]string{"--help"}, "", []string{"--help"}},
	} {
		call, err := guardBrowser(dir, instance, tc.args)
		if err != nil {
			t.Errorf("guardBrowser(%q) = %v", tc.args, err)
			continue
		}
		if call.command != tc.command || !slices.Equal(call.args, tc.want) {
			t.Errorf("guardBrowser(%q) = %q %q, want %q %q", tc.args, call.command, call.args, tc.command, tc.want)
		}
	}
}

func TestStateJSONNamesTheRunsInstanceAccountAndFixtures(t *testing.T) {
	ports := runPorts{HTTP: 8300, PLC: 2900, PDS: 2901, Fixtures: 2950, Decoy: 2951}
	state := newState("demo", "/runs/2026-12-02-demo", ports, true, time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC))
	state.PDS.Handle, state.PDS.DID = "verify-demo.test", "did:plc:verifyexample"

	var got map[string]any
	encoded, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"app":               "app-laravel",
		"slug":              "demo",
		"dir":               "/runs/2026-12-02-demo",
		"status":            "starting",
		"base_url":          "http://127.0.0.1:8300",
		"http_port":         float64(8300),
		"newsletter_domain": "newsletter.localhost",
		"logged_in":         false,
		"pds":               map[string]any{"url": "http://localhost:2901", "plc_url": "http://localhost:2900", "handle": "verify-demo.test", "did": "did:plc:verifyexample"},
		"fixtures":          map[string]any{"url": "http://127.0.0.1:2950", "decoy_url": "http://127.0.0.1:2951"},
		"ports":             []any{float64(8300), float64(2900), float64(2901), float64(2950), float64(2951)},
		"started_at":        "2026-12-02T09:00:00Z",
		"started_epoch":     float64(1796202000),
	}
	for key, value := range want {
		if encoded, _ := json.Marshal(got[key]); string(encoded) != mustJSON(t, value) {
			t.Errorf("state[%q] = %s, want %s", key, encoded, mustJSON(t, value))
		}
	}

	anonymous := newState("demo", "/runs/2026-12-02-demo", runPorts{HTTP: 8300}, false, time.Now())
	encoded, _ = json.Marshal(anonymous)
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	if got["pds"] != nil || got["fixtures"] != nil || mustJSON(t, got["ports"]) != "[8300]" {
		t.Errorf("an anonymous run's state = %s, want null pds and fixtures and only the HTTP port", encoded)
	}
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

func TestOnlyTheServerLearnsTheFixtureOrigin(t *testing.T) {
	ports := runPorts{HTTP: 8300, PLC: 2900, PDS: 2901, Fixtures: 2950, Decoy: 2951}
	state := newState("demo", "/runs/2026-12-02-demo", ports, true, time.Now())
	env := serverEnv(&state, runSecrets{AppPassword: "example-app-credential", Admins: "did:plc:verifyexample"}, "/checkout/app-laravel", "postgres://postgres@127.0.0.1:5432/verify_example", "atproto")
	values := map[string]string{}
	for _, pair := range env {
		values[pair.name] = pair.value
		if strings.Contains(pair.value, "2951") {
			t.Errorf("%s = %q tells the server the decoy port", pair.name, pair.value)
		}
	}
	for name, want := range map[string]string{
		"APP_ENV":                  "local",
		"APP_URL":                  "http://127.0.0.1:8300",
		"SERVER_HOST":              "127.0.0.1",
		"SERVER_PORT":              "8300",
		"FEED_FIXTURE_ORIGIN":      "http://127.0.0.1:2950",
		"PLC_URL":                  "http://localhost:2900",
		"ATPROTO_PDS":              "http://localhost:2901",
		"ATPROTO_PASSWORD":         "example-app-credential",
		"DEV_LOGIN_ENABLED":        "true",
		"ADMIN_DIDS":               "did:plc:verifyexample",
		"QUEUE_CONNECTION":         "database",
		"CLOUDFLARE_ORIGIN_SECRET": "",
	} {
		if got, ok := values[name]; !ok || got != want {
			t.Errorf("%s = %q (set %t), want %q", name, got, ok, want)
		}
	}

	anonymous := newState("demo", "/runs/2026-12-02-demo", runPorts{HTTP: 8300}, false, time.Now())
	for _, pair := range serverEnv(&anonymous, runSecrets{}, "/checkout/app-laravel", "postgres://postgres@127.0.0.1:5432/verify_example", "atproto") {
		if (pair.name == "FEED_FIXTURE_ORIGIN" || pair.name == "PLC_URL") && pair.value != "" {
			t.Errorf("an anonymous run sets %s = %q", pair.name, pair.value)
		}
		if pair.name == "DEV_LOGIN_ENABLED" && pair.value != "false" {
			t.Errorf("an anonymous run sets DEV_LOGIN_ENABLED = %q", pair.value)
		}
	}
}

func TestTheLocalPDSGetsTheMorgenblauPermissionSetSpelledOut(t *testing.T) {
	access := []byte(`{"id":"blue.morgen.access","defs":{"main":{"permissions":[{"resource":"repo","collection":["blue.morgen.feed.subscription","blue.morgen.feed.save"]}]}}}`)
	got, err := localOAuthScope("atproto include:blue.morgen.access repo:site.standard.graph.subscription", access)
	if want := "atproto repo:blue.morgen.feed.subscription repo:blue.morgen.feed.save repo:site.standard.graph.subscription"; err != nil || got != want {
		t.Errorf("localOAuthScope = %q, %v, want %q", got, err, want)
	}
	for _, scope := range []string{"atproto", "atproto include:example.other"} {
		if _, err := localOAuthScope(scope, access); err == nil {
			t.Errorf("localOAuthScope(%q) expanded a scope it cannot", scope)
		}
	}
	withAction := []byte(`{"id":"blue.morgen.access","defs":{"main":{"permissions":[{"resource":"repo","action":["create"],"collection":["blue.morgen.feed.save"]}]}}}`)
	if _, err := localOAuthScope("atproto include:blue.morgen.access", withAction); err == nil {
		t.Error("localOAuthScope expanded a permission with actions")
	}
}

func TestTheInertiaVersionComesFromThePageInTheHTML(t *testing.T) {
	html := `<!DOCTYPE html><html><head><title>Morgenblau</title></head><body><script data-page="app" type="application/json">{"component":"Sessions/Create","props":{"note":"\u003cb\u003e"},"url":"/login","version":"0123abcd"}</script><div id="app"></div></body></html>`
	if got, err := inertiaVersion([]byte(html)); err != nil || got != "0123abcd" {
		t.Errorf("inertiaVersion = %q, %v", got, err)
	}
	if _, err := inertiaVersion([]byte("<html><body>About</body></html>")); err == nil {
		t.Error("inertiaVersion found a version in a page without one")
	}
}
