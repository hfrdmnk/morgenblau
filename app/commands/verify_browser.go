package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/process"
)

var browserCommands = strings.Fields(`open close goto go-back go-forward reload
	snapshot find eval screenshot pdf upload
	click dblclick fill type select check uncheck hover drag
	press keydown keyup mousemove mousedown mouseup mousewheel resize
	dialog-accept dialog-dismiss
	tab-list tab-new tab-close tab-select
	console requests request request-headers request-body response-headers response-body
	list`)

var refusedBrowserOptions = []string{"config", "profile", "persistent", "browser", "cdp", "endpoint", "extension"}

var booleanBrowserOptions = strings.Fields(`headed mobile persistent submit boxes clear full-page hires httpOnly secure static global
	with-deps dry-run list force only-shell no-shell cursor annotate kill hide all g help json raw version`)

var (
	unsafeURL       = regexp.MustCompile(`[[:space:][:cntrl:]\\]`)
	optionWithValue = regexp.MustCompile(`^--([^=]+)=(.*)$`)
	negatedOption   = regexp.MustCompile(`^--no-(.+)$`)
	optionLike      = regexp.MustCompile(`^--?[^-]`)
	sessionWithVal  = regexp.MustCompile(`^-s=(.*)$`)
	shortOption     = regexp.MustCompile(`^-[A-Za-z]`)
)

type browserCall struct {
	command string
	args    []string
}

func refuse(format string, args ...any) error {
	return exitWith(2, "verify browser refused: "+format, args...)
}

func guardBrowser(dir, base string, given []string) (browserCall, error) {
	args := slices.Clone(given)
	var positions []int
	literal := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		var err error
		switch {
		case literal:
			positions = append(positions, i)
		case arg == "--":
			literal = true
		case optionWithValue.MatchString(arg):
			match := optionWithValue.FindStringSubmatch(arg)
			err = checkBrowserOption(dir, match[1], match[2])
		case negatedOption.MatchString(arg):
			err = checkBrowserOption(dir, negatedOption.FindStringSubmatch(arg)[1], "false")
		case strings.HasPrefix(arg, "--") && len(arg) > 2 || arg == "-s":
			key, value := strings.TrimPrefix(arg, "--"), ""
			if arg == "-s" {
				key = "s"
			}
			next := ""
			if i+1 < len(args) {
				next = args[i+1]
			}
			switch {
			case i+1 < len(args) && !optionLike.MatchString(next) && !slices.Contains(booleanBrowserOptions, key):
				value = next
				i++
			case next == "true" || next == "false":
				i++
			}
			err = checkBrowserOption(dir, key, value)
		case sessionWithVal.MatchString(arg):
			err = checkBrowserOption(dir, "s", sessionWithVal.FindStringSubmatch(arg)[1])
		case shortOption.MatchString(arg):
			err = refuse("the short option %s is not supported; use its long form.", arg)
		default:
			positions = append(positions, i)
		}
		if err != nil {
			return browserCall{}, err
		}
	}
	if len(positions) == 0 {
		return browserCall{args: args}, nil
	}
	command := args[positions[0]]
	if !slices.Contains(browserCommands, command) {
		return browserCall{}, refuse("'%s' is not a page-level command (see browserCommands in commands/verify_browser.go).", command)
	}
	for _, position := range positions[1:] {
		switch command {
		case "open", "goto", "tab-new":
			url, err := checkBrowserURL(base, args[position])
			if err != nil {
				return browserCall{}, err
			}
			args[position] = url
		case "upload":
			if err := checkEvidencePath(dir, args[position]); err != nil {
				return browserCall{}, err
			}
		}
	}
	return browserCall{command: command, args: args}, nil
}

func checkBrowserOption(dir, key, value string) error {
	if slices.Contains(refusedBrowserOptions, key) {
		return refuse("--%s points the driver at another browser, profile or config file.", key)
	}
	switch key {
	case "filename":
		return checkEvidencePath(dir, value)
	case "s", "session":
		return refuse("the session is the run's slug; start another run for a second browser.")
	}
	return nil
}

func checkBrowserURL(base, url string) (string, error) {
	switch {
	case unsafeURL.MatchString(url):
		return "", refuse("the URL %s holds whitespace, a control character or a backslash.", url)
	case url == "about:blank" || url == base || strings.HasPrefix(url, base+"/"):
		return url, nil
	case strings.HasPrefix(url, "/") && !strings.HasPrefix(url, "//"):
		return base + url, nil
	}
	return "", refuse("%s is not on this run's instance (%s); pass a /path.", url, base)
}

func checkEvidencePath(dir, given string) error {
	if given == "" {
		return refuse("a file argument needs a path inside the evidence dir.")
	}
	if strings.Contains("/"+given+"/", "/../") {
		return refuse("%s climbs with '..'; name a path inside the evidence dir.", given)
	}
	path := given
	if !filepath.IsAbs(path) {
		path = dir + "/" + path
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return refuse("the evidence dir %s is unreadable.", dir)
	}
	existing, rest := filepath.Clean(path), ""
	for {
		if _, err := os.Lstat(existing); err == nil || existing == filepath.Dir(existing) {
			break
		}
		rest = "/" + filepath.Base(existing) + rest
		existing = filepath.Dir(existing)
	}
	var real string
	if info, err := os.Stat(existing); err == nil && info.IsDir() {
		resolved, err := filepath.EvalSymlinks(existing)
		if err != nil {
			return refuse("%s is unreadable.", given)
		}
		real = resolved + rest
	} else if link, err := os.Lstat(existing); err == nil && link.Mode()&os.ModeSymlink != 0 {
		return refuse("%s is a symlink.", given)
	} else {
		parent, err := filepath.EvalSymlinks(filepath.Dir(existing))
		if err != nil {
			return refuse("%s is unreadable.", given)
		}
		real = parent + "/" + filepath.Base(existing) + rest
	}
	switch {
	case real == root+"/run" || strings.HasPrefix(real, root+"/run/"):
		return refuse("%s is inside run/, which holds the session cookie and the account.", given)
	case strings.HasPrefix(real, root+"/"):
		return nil
	}
	return refuse("%s resolves outside the evidence dir %s.", given, dir)
}

type VerifyBrowser struct{}

func (*VerifyBrowser) Name() string { return "verify:browser" }
func (*VerifyBrowser) Description() string {
	return "Drive the run's browser session: page-level playwright-cli commands only, put -- before driver options"
}

func (*VerifyBrowser) Arguments() []laravel.Argument {
	return []laravel.Argument{
		slugArgument(),
		{Name: "COMMAND", Description: "A playwright-cli command and its arguments; a /path expands to the instance, fill-password <target> types the account password", Many: true},
	}
}

func browserSession(state *runState) string {
	return "laravel-" + state.Slug
}

func (*VerifyBrowser) Run(ctx context.Context, c *console.Console) error {
	ck, state, err := findRun(ctx, c.Args[0])
	if err != nil {
		return err
	}
	args := c.Args[1:]
	if len(args) == 0 {
		return fmt.Errorf("browser needs a playwright-cli command; see: laravel verify:browser %s -- --help", state.Slug)
	}
	if err := requireIntactPDS(state); err != nil {
		return err
	}
	home, _ := os.UserHomeDir()
	for _, config := range []string{filepath.Join(state.Dir, ".playwright", "cli.config.json"), filepath.Join(home, ".playwright", "cli.config.json")} {
		if _, err := os.Lstat(config); err == nil {
			return refuse("%s would reconfigure the driver; move it away first.", config)
		}
	}
	driver := browserDriver(state, c)
	if args[0] == "fill-password" {
		if len(args) != 2 || strings.HasPrefix(args[1], "-") {
			return refuse("fill-password takes one target, e.g. \"getByRole('textbox', { name: 'Password' })\".")
		}
		return fillPassword(ctx, c, ck, state, args[1])
	}
	call, err := guardBrowser(state.Dir, state.BaseURL, args)
	if err != nil {
		return err
	}
	if call.command == "open" {
		config, err := writeBrowserSecrets(state)
		if err != nil {
			return err
		}
		call.args = append([]string{"--config=" + config}, call.args...)
	}
	res, err := driver.Run(ctx, ck.playwrightCLI(), append([]string{"-s=" + browserSession(state)}, call.args...)...)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return console.Exit(max(res.ExitCode, 1))
	}
	return nil
}

func browserDriver(state *runState, c *console.Console) *process.Runner {
	driver := process.Dir(state.Dir).Timeout(10 * time.Minute).Stdout(c.Stdout()).Stderr(c.Stderr())
	for _, pair := range os.Environ() {
		name, _, _ := strings.Cut(pair, "=")
		if strings.HasPrefix(name, "PLAYWRIGHT_") || strings.HasPrefix(name, "PWTEST_") || strings.HasPrefix(name, "PW_") || name == "NODE_OPTIONS" {
			driver = driver.UnsetEnv(name)
		}
	}
	return driver
}

func writeBrowserSecrets(state *runState) (string, error) {
	config := state.runFile("playwright.config.json")
	secrets := map[string]string{}
	if account, err := readAccount(state); err == nil {
		secrets = map[string]string{"MORGENBLAU_VERIFY_PASSWORD": account.Password, "MORGENBLAU_VERIFY_APP_PASSWORD": account.AppPassword}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return config, writePrivateJSON(config, map[string]any{"secrets": secrets})
}

func fillPassword(ctx context.Context, c *console.Console, ck checkout, state *runState, target string) error {
	if err := requireAccount(state); err != nil {
		return err
	}
	if _, err := os.Stat(state.runFile("playwright.config.json")); err != nil {
		return errors.New("open the browser first so its secret redaction is configured")
	}
	res, err := process.Dir(state.Dir).Timeout(2*time.Minute).Run(ctx, ck.playwrightCLI(), "-s="+browserSession(state), "fill", target, "MORGENBLAU_VERIFY_PASSWORD")
	if err != nil || res.ExitCode != 0 {
		return errors.New("fill-password failed; check the target with snapshot, or reopen the browser first")
	}
	say(c, "filled the run account password into %s", target)
	return nil
}
