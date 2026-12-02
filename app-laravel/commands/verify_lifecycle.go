package commands

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/process"
)

const staleAfter = 3 * time.Hour

var runProcesses = []string{"server", "worker", "pds", "fixtures"}

type VerifyDoctor struct{}

func (*VerifyDoctor) Name() string { return "verify:doctor" }
func (*VerifyDoctor) Description() string {
	return "Check this machine can verify app-laravel; exit 0 ok, 3 no local PDS (anonymous only), 1 fail"
}

func (*VerifyDoctor) Run(ctx context.Context, c *console.Console) error {
	ck, err := checkoutOf(ctx)
	if err != nil {
		return err
	}
	failed := false
	ok := func(message string) { c.Linef("  ok    %s", message) }
	bad := func(message string) { c.Linef("  FAIL  %s", message); failed = true }
	tools := []string{"go", "node", "git"}
	if inOrb() {
		tools = append(tools, "amp", "systemctl")
	}
	for _, tool := range tools {
		if res, err := process.Run(ctx, "sh", "-c", `command -v "$1"`, "sh", tool); err == nil && res.ExitCode == 0 {
			ok(tool + " on PATH")
		} else {
			bad(tool + " missing")
		}
	}
	if _, err := os.Stat(filepath.Join(ck.app, "public", "build", "manifest.json")); err == nil {
		ok("frontend build present (public/build); rebuild with bun run build after frontend changes")
	} else {
		bad("frontend build missing; run: bun run build (in app-laravel)")
	}
	if err := toolsInstalled(ck); err == nil {
		ok("verify tools installed (" + ck.tools + ")")
	} else {
		bad("verify tools missing or outdated (" + err.Error() + "); run: bun install --cwd " + ck.tools + " --frozen-lockfile")
	}
	if browserReady(ctx, ck) {
		ok("Chrome launches for the browser driver")
	} else {
		bad("Chrome missing or unusable; run: " + filepath.Join(ck.tools, "node_modules", ".bin", "playwright-core") + " install chrome --with-deps")
	}
	if res, err := process.Dir(ck.root).Run(ctx, "git", "check-ignore", "-q", evidencePath); err == nil && res.ExitCode == 0 {
		ok(evidencePath + " is gitignored")
	} else {
		bad(evidencePath + " is not gitignored")
	}
	if err := postgresReady(ctx); err == nil {
		ok("Postgres answers and lets the DATABASE_URL user create databases")
	} else {
		bad("Postgres: " + err.Error() + "; start it with: amp orb service start postgres")
	}
	ok("instances force APP_ENV=local, a fresh APP_KEY and secrets, their own database, loopback-only listeners")
	if failed {
		c.Line("doctor: FAIL")
		return console.Exit(1)
	}
	if major := nodeMajor(ctx); major >= nodeMajorMin {
		ok(fmt.Sprintf("node %d runs the local PDS", major))
		c.Line("doctor: ok")
		return nil
	}
	c.Linef("  BLOCKED  node %d or newer is missing; the local PDS needs it", nodeMajorMin)
	c.Line("doctor: anonymous only (signed-in surfaces are blocked)")
	return console.Exit(3)
}

func nodeMajor(ctx context.Context) int {
	res, err := process.Run(ctx, "node", "-p", `process.versions.node.split(".")[0]`)
	if err != nil || res.ExitCode != 0 {
		return 0
	}
	major, _ := strconv.Atoi(strings.TrimSpace(res.Output))
	return major
}

func toolsInstalled(ck checkout) error {
	var manifest struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	raw, err := os.ReadFile(filepath.Join(ck.tools, "package.json"))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return err
	}
	for name, want := range manifest.Dependencies {
		var installed struct {
			Version string `json:"version"`
		}
		raw, err := os.ReadFile(filepath.Join(ck.tools, "node_modules", name, "package.json"))
		if err != nil || json.Unmarshal(raw, &installed) != nil || installed.Version != want {
			return fmt.Errorf("%s %s is not installed", name, want)
		}
	}
	return nil
}

func browserReady(ctx context.Context, ck checkout) bool {
	script := `const { chromium } = require(process.argv[1]);
(async () => { const browser = await chromium.launch({ channel: "chrome" }); await browser.close(); })().catch(() => { process.exitCode = 1; });`
	res, err := process.Timeout(time.Minute).Run(ctx, "node", "-e", script, filepath.Join(ck.tools, "node_modules", "playwright-core"))
	return err == nil && res.ExitCode == 0
}

func postgresReady(ctx context.Context) error {
	server, err := openDatabase(ctx, "postgres")
	if err != nil {
		return err
	}
	defer server.Close()
	var allowed bool
	if err := server.QueryRowContext(ctx, "select rolcreatedb or rolsuper from pg_roles where rolname = current_user").Scan(&allowed); err != nil {
		return err
	}
	if !allowed {
		return errors.New("the DATABASE_URL user may not create databases")
	}
	return nil
}

type VerifyDown struct {
	dryRun bool
}

func (*VerifyDown) Name() string { return "verify:down" }
func (*VerifyDown) Description() string {
	return "Close the browser, stop what verify:up started, drop the run database, the PDS data and the account"
}

func (d *VerifyDown) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&d.dryRun, "dry-run", false, "Say what would stop and be deleted")
}

func (*VerifyDown) Arguments() []laravel.Argument {
	return []laravel.Argument{slugArgument()}
}

func (d *VerifyDown) Run(ctx context.Context, c *console.Console) error {
	ck, state, err := findRun(ctx, c.Args[0])
	if err != nil {
		return err
	}
	return downRun(ctx, c, ck, state, d.dryRun)
}

func downRun(ctx context.Context, c *console.Console, ck checkout, state *runState, dryRun bool) error {
	if dryRun {
		say(c, "would stop the recorded services (server, worker, pds, fixtures), close browser session %s, drop database %s, delete the PDS data, the account and the run secrets", browserSession(state), state.Database)
		return nil
	}
	_, _ = process.Dir(state.Dir).Timeout(30*time.Second).Run(ctx, ck.playwrightCLI(), "-s="+browserSession(state), "close")
	failed := false
	for _, name := range runProcesses {
		if service := state.Services[name]; service != "" {
			if res, err := process.Timeout(time.Minute).Run(ctx, "amp", "orb", "service", "stop", service); err != nil || res.ExitCode != 0 {
				say(c, "could not stop %s", service)
				failed = true
			}
		} else if pid := ownedPid(state, name); pid != 0 {
			stopTree(pid)
		}
	}
	if failed {
		return errors.New("some services could not stop; run data kept")
	}
	if err := dropDatabase(ctx, state.Database); err != nil {
		return fmt.Errorf("drop database %s: %w; run data kept", state.Database, err)
	}
	for _, name := range []string{"cookies.json", "morgenblau", "pds", "base", "account.json", "secrets.json", "playwright.config.json"} {
		if err := os.RemoveAll(state.runFile(name)); err != nil {
			return err
		}
	}
	for _, name := range runProcesses {
		_ = os.Remove(state.runFile(name + ".sh"))
		_ = os.Remove(state.runFile(name + ".pid"))
	}
	state.Status, state.LoggedIn = "down", false
	if err := state.save(); err != nil {
		return err
	}
	say(c, "down: %s; evidence kept in %s", state.Slug, state.Dir)
	return nil
}

type staleness int

const (
	runFresh staleness = iota
	runStale
	runBlocked
)

func staleReason(ctx context.Context, state *runState) (staleness, string) {
	if state.Status == "starting" {
		if !alive(state.StartupPid) || pidStart(state.StartupPid) != state.StartupStart {
			return runStale, "its startup process is gone"
		}
		return runFresh, ""
	}
	if pdsRestarted(state) {
		return runStale, "its PDS restarted and lost the account"
	}
	dead := ""
	names := make([]string, 0, len(state.Pids))
	for name := range state.Pids {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		switch processStatus(ctx, state, name) {
		case "no":
			dead = name
		case "unknown":
			return runBlocked, fmt.Sprintf("its %s supervisor status is unavailable", name)
		}
	}
	if dead != "" {
		return runStale, fmt.Sprintf("its %s process is gone", dead)
	}
	if time.Since(time.Unix(state.StartedEpoch, 0)) > staleAfter {
		return runStale, fmt.Sprintf("started over %d hours ago", int(staleAfter.Hours()))
	}
	return runFresh, ""
}

func allRuns(ck checkout) []*runState {
	files, _ := filepath.Glob(filepath.Join(ck.runs, "*", "run", "state.json"))
	var states []*runState
	for _, file := range files {
		if state, err := loadState(filepath.Dir(filepath.Dir(file))); err == nil {
			states = append(states, state)
		}
	}
	return states
}

type VerifyStale struct {
	dryRun bool
}

func (*VerifyStale) Name() string { return "verify:stale" }
func (*VerifyStale) Description() string {
	return "Run verify:down for every app-laravel run with a dead process or started over three hours ago"
}

func (s *VerifyStale) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&s.dryRun, "dry-run", false, "List the stale runs without stopping them")
}

func (s *VerifyStale) Run(ctx context.Context, c *console.Console) error {
	ck, err := checkoutOf(ctx)
	if err != nil {
		return err
	}
	failed := false
	for _, state := range allRuns(ck) {
		if state.Status != "up" && state.Status != "starting" {
			continue
		}
		switch verdict, reason := staleReason(ctx, state); verdict {
		case runStale:
			say(c, "stale: %s (%s)", state.Slug, reason)
			if err := downRun(ctx, c, ck, state, s.dryRun); err != nil {
				say(c, "%v", err)
				failed = true
			}
		case runBlocked:
			say(c, "blocked: %s (%s)", state.Slug, reason)
			failed = true
		}
	}
	if failed {
		return console.Exit(1)
	}
	return nil
}

type VerifyStatus struct{}

func (*VerifyStatus) Name() string { return "verify:status" }
func (*VerifyStatus) Description() string {
	return "List app-laravel runs and whether their processes are alive, one JSON object per line"
}

func (*VerifyStatus) Run(ctx context.Context, c *console.Console) error {
	ck, err := checkoutOf(ctx)
	if err != nil {
		return err
	}
	for _, state := range allRuns(ck) {
		pds := processStatus(ctx, state, "pds")
		if pdsRestarted(state) {
			pds = "restarted"
		}
		handle := ""
		if state.PDS != nil {
			handle = state.PDS.Handle
		}
		line, err := json.Marshal(map[string]any{
			"slug": state.Slug, "status": state.Status, "base_url": state.BaseURL, "logged_in": state.LoggedIn, "handle": handle,
			"server_alive": processStatus(ctx, state, "server"), "worker_alive": processStatus(ctx, state, "worker"),
			"pds_alive": pds, "fixtures_alive": processStatus(ctx, state, "fixtures"), "database": state.Database, "dir": state.Dir,
		})
		if err != nil {
			return err
		}
		c.Line(string(line))
	}
	return nil
}
