package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/process"
)

const (
	newsletterDomain = "newsletter.localhost"
	nodeMajorMin     = 22
	toolsPath        = ".agents/skills/verify-morgenblau/tools"
	evidencePath     = ".scratch/verify"
	runsFolder       = "laravel"
)

var Verify = []laravel.Command{
	&VerifyDoctor{},
	&VerifyUp{},
	&VerifyLogin{},
	&VerifyOAuth{},
	&VerifyWait{},
	&VerifyVisit{},
	&VerifyInspect{},
	&VerifyMail{},
	&VerifyForeign{},
	&VerifyPublication{},
	&VerifyBrowser{},
	&VerifyDown{},
	&VerifyStale{},
	&VerifyStatus{},
}

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

func checkSlug(slug string) error {
	if !slugPattern.MatchString(slug) {
		return fmt.Errorf("slug '%s' must be lowercase letters, digits and dashes", slug)
	}
	return nil
}

var outNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func checkOutName(name string) error {
	if name != "" && (!outNamePattern.MatchString(name) || strings.Contains(name, "..")) {
		return fmt.Errorf("--out takes a file name inside the evidence dir, not '%s'", name)
	}
	return nil
}

type checkout struct {
	app      string
	root     string
	tools    string
	evidence string
	runs     string
}

func checkoutOf(ctx context.Context) (checkout, error) {
	app := config.From(ctx).App.BasePath
	res, err := process.Dir(app).EnsureSuccessful().Run(ctx, "git", "rev-parse", "--show-toplevel")
	if err != nil {
		return checkout{}, fmt.Errorf("find the repository root: %w", err)
	}
	root := strings.TrimSpace(res.Output)
	evidence := filepath.Join(root, evidencePath)
	return checkout{
		app:      app,
		root:     root,
		tools:    filepath.Join(root, toolsPath),
		evidence: evidence,
		runs:     filepath.Join(evidence, runsFolder),
	}, nil
}

func (c checkout) playwrightCLI() string {
	return filepath.Join(c.tools, "node_modules", ".bin", "playwright-cli")
}

func findRun(ctx context.Context, slug string) (checkout, *runState, error) {
	if err := checkSlug(slug); err != nil {
		return checkout{}, nil, err
	}
	ck, err := checkoutOf(ctx)
	if err != nil {
		return checkout{}, nil, err
	}
	matches, _ := filepath.Glob(filepath.Join(ck.runs, "????-??-??-"+slug))
	slices.Sort(matches)
	for i := len(matches) - 1; i >= 0; i-- {
		if state, err := loadState(matches[i]); err == nil {
			return ck, state, nil
		}
	}
	return ck, nil, fmt.Errorf("no run for slug '%s'; start one with: laravel verify:up %s", slug, slug)
}

func exitWith(code int, format string, args ...any) error {
	return &console.ExitError{Code: code, Err: fmt.Errorf(format, args...)}
}

var errNoAccount = exitWith(3, "this run has no local PDS account (doctor exit 3); signed-in surfaces are blocked.")

func requireAccount(state *runState) error {
	if state.PDS == nil {
		return errNoAccount
	}
	return nil
}

func say(c *console.Console, format string, args ...any) {
	_, _ = fmt.Fprintf(c.Stderr(), format+"\n", args...)
}

func printJSON(w io.Writer, value any) error {
	encoded, err := marshalIndent(value)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "%s\n", encoded)
	return err
}

func slugArgument() laravel.Argument {
	return laravel.Argument{Name: "SLUG", Description: "The run's slug, as given to verify:up", Required: true}
}

var errRunDown = errors.New("the run is down")
