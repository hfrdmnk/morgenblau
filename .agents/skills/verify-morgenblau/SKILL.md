---
name: verify-morgenblau
description: "Drive the real Morgenblau app like a user to prove a change works or reproduce a bug: an instance with its own ports, Postgres database and queue worker, the Inertia pages in a real browser and over HTTP, newsletters through the PostShiba webhook, sync jobs, evidence in .scratch/verify/laravel/, outcome pass, fail or blocked. Each run gets its own throwaway PDS, account and local fixture feeds, so runs are parallel-safe, need no network for feeds, and no record lands on a PDS outside the run. Also says which static checks (Go tests, vet, gofmt, Bun typecheck, tests, lint, format, build) a change needs. Use after any user-facing change, before opening a PR, when asked to verify, reproduce or show proof, and when a feature file in features/ matches the work."
---

# Verify Morgenblau

Prove behavior on a running instance, not only in tests. Pick the feature file in [features/](features/README.md) that matches the change, run the protocol below, and report the outcome. Run the static checks for the change type as well; they do not replace the drive.

Every lever is a `verify:*` console command in `commands/verify*.go`. They are registered only when `APP_ENV=local` (`commands.RegisterLocal`), so a production binary does not have them. Build once and run them from `app/`, whose `.env` gives `APP_ENV=local` and the Postgres server in `DATABASE_URL`:

```sh
go build -o /tmp/morgenblau .
V=/tmp/morgenblau
$V verify:doctor
```

Do not use `go run .`, which turns every non-zero exit into `1`. `verify:up` builds the working tree into each run, so rebuild `/tmp/morgenblau` only when `commands/verify*.go` change. `$V help verify:<lever>` gives a lever's flags; `$V list` lists them. Where the `laravel` CLI is installed, `laravel verify:<lever>` runs the same commands, and the levers' own messages name them that way.

Source paths in this skill and its feature files, and the static-check commands, are relative to `app/`.

Exit codes: `0` ok, `1` failure, `2` a usage error or a refused browser command, `3` a signed-in lever on a run without a local PDS.

## Doctor

Run `$V verify:doctor` before the first drive and again after anything surprising. It checks `go`, `node` and `git` (plus `amp` and `systemctl` in an orb), the frontend build in `public/build`, the `tools/` package (the PDS and the browser driver) at the versions `tools/package.json` pins, a Chrome launch for the driver, that `.scratch/verify` is gitignored, and that Postgres answers and lets the `DATABASE_URL` user create databases. Each failing line names its fix.

Exit `0`: prerequisites are available and Node 22 or newer runs the local PDS. Exit `3`: everything else is there but Node is too old for the local PDS, so only anonymous surfaces (public pages, auth denial, webhook delivery, jobs without a session) can be driven; every signed-in step is `blocked` with that reason. Exit `1`: fix what it names first. `.agents/setup` provisions the orb prerequisites; doctor does not prove application behavior.

Runs need nothing beyond `app/.env`'s `DATABASE_URL`. `verify:up` boots a throwaway PLC and PDS from [`tools/boot.mjs`](tools/boot.mjs) (`@atproto/dev-env`, pinned with the browser driver in `tools/package.json`), creates one `.test` account on it, hosts the working tree's `app/lexicons/blue/morgen/` lexicons on a `lexicons.test` account and points the PDS's lexicon resolution there (so OAuth consents to the working tree's `blue.morgen.access`, space permission included, before anything is published), starts the fixture feed server from [`tools/feed-fixtures.mjs`](tools/feed-fixtures.mjs), builds the working tree into `run/morgenblau`, creates the run's database and runs `migrate --force` on it, then starts the server (`serve`) and a queue worker (`queue:work`) with fresh secrets pointed at that account. `verify:down` deletes all of it.

The levers are a Go binary and a Node package, so Amp and Claude Code drive them the same way; only process supervision differs (below).

A sandboxed shell may be unable to bind ports, reach Postgres or run `node`; rerun the lever outside the sandbox before calling the run `blocked`.

## Levers

| Need | Command |
|---|---|
| Isolated instance: own HTTP, PLC, PDS and fixture feed ports, fresh migrated Postgres database, queue worker, own account | `$V verify:up <slug>` (`--admin` puts the account in `ADMIN_DIDS`) prints state JSON: `base_url`, `database`, `dir` (the evidence dir), `pds` with `handle` and `did`, `fixtures` with `url` and `decoy_url`; `pds` and `fixtures` are `null` when doctor exits `3` |
| Sign the run's cookie jar in as the run's account, then wait for the login sync | `$V verify:login <slug>` (dev login) or `$V verify:oauth <slug>` (real OAuth through the run's PDS) |
| Wait for background work | `$V verify:wait <slug>` (`--timeout 120`) |
| Visit a page or route as the browser does, as the account or anonymously | `$V verify:visit <slug> GET /sources --out sources` (`--data JSON`, `--anon`, `--only props`) |
| Read state as JSON | `$V verify:inspect <slug> --out inspect-before` |
| Browser | `$V verify:browser <slug> -- <playwright-cli command>`; `$V verify:browser <slug> -- --help` for the driver's commands |
| Deliver a newsletter to the instance | `$V verify:mail <slug> --to <address>` (`--from`, `--subject`, `--eml FILE` for your own message) |
| Arrange a second reader with a newsletter address | `$V verify:foreign <slug>` prints `{did, address}` |
| Give the fixture site a Standardfeed publication | `$V verify:publication <slug>` creates a `publisher-<random>.test` account on the run's PDS, publishes a `site.standard.publication` whose `url` is `fixtures.url` with two documents, and has the fixture server answer `/.well-known/site.standard.publication` with its AT-URI (`404` until then); prints `{handle, did, uri, url}`, the same on every call after one succeeds; a call that failed part way leaves its account unused, so just call it again |
| Clean up this run | `$V verify:down <slug>` (`--dry-run` first when unsure) |
| List runs and whether their processes are alive | `$V verify:status`, one JSON object per run with `server_alive`, `worker_alive`, `pds_alive` and `fixtures_alive` (`yes`, `no`, `unknown`, and `restarted` for the PDS) |
| Sweep runs left behind: a recorded process died, the PDS restarted, or the run started over three hours ago; other agents' live runs stay up | `$V verify:stale` (`--dry-run` lists them) |

The `--` in `verify:browser` keeps the driver's options away from Laravel's parser.

The instance runs the working tree with `APP_ENV=local`, a fresh `APP_KEY`, OAuth key and `POSTSHIBA_WEBHOOK_SECRET`, its own database `verify_<hash>_<slug>` on the server in `app/.env`'s `DATABASE_URL`, database sessions, cache and queue, the `log` mailer, its own PDS and `DEV_LOGIN_ENABLED` unless doctor exits `3`, and newsletters on `newsletter.localhost`; `serverEnv` in `commands/verify_up.go` owns the list. It runs from the run dir with `APP_BASE_PATH` pointing at a copy of `public/` made of symlinks without `hot`, so it never reads `.env` or a `public/hot` file and serves the built `public/build`: run `bun run build` after frontend changes. There is no Vite dev server and no SMTP receiver; newsletters arrive only through the webhook. The worker runs the sync, fetch and newsletter jobs, so a step that dispatches work is done only after `verify:wait`. No scheduler runs, so the tasks in `commands/schedule.go` (feed refresh, web-source polls, sweeps) never fire on a run.

`PLC_URL`, the loopback PDS and `FEED_FIXTURE_ORIGIN` are local-only exceptions: `localnet.Load` (`localnet/localnet.go`) honors them only beside a `PLC_URL` under `APP_ENV=local`. The fixture origin is the one loopback port feed fetching and discovery may reach. The decoy beside it serves a valid feed on a port the instance is never told, so negative proofs can show that other loopback ports and redirects off the fixture origin stay blocked. `curl -X POST <fixtures.url>/control/toggle/down` (or `up`) flips `/feeds/toggle.xml` between `503` and a valid feed for failure-and-recovery recipes. `/control/hold/on` makes `/feeds/held.xml` wait until `/control/hold/off` (release within 30 seconds, the fetch timeout), so a fetch job stays in flight; arm it after the add-source preview, which fetches the feed too. A run never touches the database named in `.env`, `.env` itself, or a server the user already runs.

`up` sets or blanks only the variables `serverEnv` names; every other variable reaches the server and the worker from the environment they start in, which in an orb is the supervised service's environment with the orb's secrets. That is deliberate: an `ANTHROPIC_API_KEY` there turns on the generator's model steps, which spend on that key ([generated-feeds](features/generated-feeds.md)). Unrelated tokens reach the processes too, though the app reads none of them; never dump the process environment into evidence.

In an Amp orb (`AMP_ORB=1`), `startProcess` (`commands/verify_process.go`) runs the PDS, the fixture server, the server and the worker as `amp orb service` units named `verify-<hash>-<name>`, and `processStatus` reads their liveness from systemd, so a restarted service's old PID cannot make it stale. Elsewhere each runs in its own session and liveness is the recorded PID with its start time. The PDS is the exception: dev-env keeps its PLC in memory, so a restarted PDS has lost the account. `pdsRestarted` detects it from `run/pds.pid`; signed-in `visit`, `login`, `oauth` and `browser` then stop with the reason, `status` shows `pds_alive: restarted`, and `stale` reclaims the run. Each process logs to `<name>.log` in the evidence dir (`server.log`, `worker.log`, `pds.log`, `fixtures.log`), appending across service restarts, so `pds.log` keeps why it exited. Unavailable supervisor status is `unknown`; `stale` reports the run `blocked`, keeps it and exits `1`. A `starting` run belongs to its recorded startup process; `stale` reclaims it when that owner is gone, never while startup is still live. `up` claims ports under `.scratch/verify/.ports.lock`, refuses a slug that is already up today, and runs `down` on what it started when it fails. Use a unique feature-prefixed slug for every concurrent attempt.

`verify:visit` sends what the Inertia client sends. It reads the Inertia version from the page's HTML: the path itself for a `GET`, and the last page the jar visited for a write, which it also sends as the `Referer`. It then sends the Inertia request with the `X-XSRF-TOKEN` from the cookie jar, follows redirects as the client does, loads deferred props, and prints the page object. A route that renders no Inertia page (a JSON lookup, a feed, a download) prints its raw body. An `inertia.Location` answer prints `{"location": ...}` with status `409`. Each redirect appears on stderr as `redirect:` beside `status:`; `--out NAME` keeps `NAME.json` and `NAME.status` in the evidence dir. `--anon` uses an empty jar and leaves the last page alone. `--only a,b` follows a `GET` page with a partial reload of those props, as `router.reload({ only })` does, for `inertia.Optional` props. [features/README.md](features/README.md) says how pages, writes and refusals read.

`verify:inspect` reads the run's database: `counts` for `users`, `feeds`, `feed_entries`, `subscriptions`, `saves`, `oauth_sessions`, `sync_runs`, `jobs`, `failed_jobs` and the newsletter tables, the `subscriptions` and `saves` rows by DID, the newsletter addresses, sources, receipts and messages (each `entry_slug` from the `slug` column), and the `sync_runs` list (`kind`, `trigger`, `status`, `feed_url`). `SnapshotRun` in `commands/verify_data.go` owns the keys.

`verify:mail` runs the run's own binary's `newsletter:send` against `/webhooks/postshiba` with the run's webhook secret, logs to `mail.log`, then waits like `verify:wait`. The sample comes from `sample@sender.example` with the subject `Morgenblau local newsletter sample`, one inline CID image and one remote image. The webhook drops mail for an unknown address with `204`, so `mail` exits `0` for it too.

In the browser, sign in the way a user does: open `/login` and click `Log me in` (`$V verify:browser <slug> -- click "getByRole('button', { name: 'Log me in' })"`). The browser session (`laravel-<slug>`) and the cookie jar keep separate Laravel sessions, so sign in in each one you drive. After a dev login both ride the server's one dev PDS session (`LoginDev` in `atsession/dev.go`), signed in with the account's full password because the PDS refuses app passwords on every space method, so logging out in one signs the other out on its next request. For real OAuth, type the run's handle (`pds.handle`) on `/login`, click `Continue`, put the password in with `$V verify:browser <slug> fill-password <target>`, and click `Sign in` and `Authorize`; [sign-in](features/sign-in.md) has the steps. `open` installs the lever-owned secret map from `run/playwright.config.json`; `fill-password` needs an open browser and passes only its secret key, never the password in argv. Target elements by role and accessible name, then label; read the page with `snapshot` or `find`. Use a snapshot ref only for a control without an accessible name, never class names or DOM position. Browser sessions are not supervised: after a lost session, reopen and authenticate again; application-service supervision does not prove browser continuity.

`verify:browser` runs without a prompt, so `guardBrowser` (`commands/verify_browser.go`) passes only the page-level commands in `browserCommands` and refuses the rest with exit `2` and a one-line reason. `open`, `goto` and `tab-new` take only `about:blank` or this run's instance (pass a `/path`). Options that repoint the driver (`--config`, `--profile`, `--persistent`, `--browser`, `--cdp`, `--endpoint`, `--extension`), a second session (`-s`, `--session`) and short options are refused, and `run-code` is not a page-level command. Every `--filename` and every `upload` file must resolve inside the evidence dir and outside `run/`, without `..` or a symlink; relative names resolve from the evidence dir. A `.playwright/cli.config.json` in the evidence dir or the home dir is refused, and the driver runs without `PLAYWRIGHT_*`, `PW_*`, `PWTEST_*` and `NODE_OPTIONS`. Page JavaScript goes through `eval`, and waiting for a navigation is a repeated `eval "() => location.href" --raw`. The driver runs from the evidence dir, so snapshots, console logs and downloads land in `$E/.playwright-cli/`.

## Protocol

1. `$V verify:stale`, then `$V verify:doctor`.
2. `$V verify:up <slug>`, with the slug named after the feature file. The evidence dir is `.scratch/verify/laravel/<YYYY-MM-DD>-<slug>/` (`dir` in the state); call it `E`.
3. For signed-in features, `$V verify:login <slug>`, or `$V verify:oauth <slug>` when the change touches sign-in or sessions.
4. `$V verify:inspect <slug> --out inspect-before`.
5. Follow the feature file through its user path. After an action that dispatches work, run `$V verify:wait <slug>`, then assert.
6. Capture the evidence the feature file names, then `$V verify:inspect <slug> --out inspect-after` and compare: `diff <(jq -S .counts $E/inspect-before.json) <(jq -S .counts $E/inspect-after.json)`.
7. Run the feature file's negative proofs.
8. `$V verify:down <slug>`. It closes the browser session, stops the services `up` recorded (server, worker, PDS, fixtures), drops the run database, and removes the PDS data, the account, the cookie jar, the run binary and the run secrets. When a service will not stop it keeps the run data and says so. Confirm `E` still holds the evidence.
9. Report.

A failed or abandoned attempt still runs step 8.

## Reproduce a bug

Run the same protocol with the report's steps in place of the feature file's user path, starting from the nearest feature file. A reproduction ends `fail` with evidence of the misbehavior; when the steps behave correctly, the outcome is `pass` and the report names what was tried. After the fix, drive the same steps again for the `pass`.

## Static checks by change type

Run them from `app/`; `package.json` owns the Bun scripts. Pick by what changed and report actual results:

- **Go, while working:** the focused package and test (`go test ./tests/feature/<area> -run <Test> -count=1`, or `./<pkg>`). Tests run against the local Postgres in `DATABASE_URL` ([`app/AGENTS.md`](../../../app/AGENTS.md), Database), so start it first. **Finishing Go work:** `go test -p 2 -count=1 ./...` (keep `-p 2` or lower), `go vet ./...` and `gofmt -l .`, which must print nothing.
- **Frontend:** the relevant test files while working (`bun test <file>`); finish with `bun check`, `bun run test`, `bun run lint`, `bun fmt --check` and `bun run build`. A drive needs the build anyway. `resources/js/AGENTS.md` owns the per-branch `doctor` rule.
- **Schema:** migrations are Go files in `database/migrations/`. Try them on a run's disposable database (`verify:up` migrates a fresh one), never on the database in `.env`, then run the full Go suite.
- **Verification levers:** `go test ./commands ./tests/feature/verify -count=1` (`commands/verify_guards_test.go`, `tests/feature/verify/inspect_test.go`), plus a disposable live drive through the changed lever. Browser redaction changes also drive `fill-password` and read the evidence for the password; `oauth` or `tools/package.json` changes also drive `verify:oauth`. Each such drive starts and cleans up its own run and keeps safe proof under `.scratch/verify/laravel/`.
- **Always:** `git diff --check` and a read of the final diff, new files included. Docs-only changes need content, link and format checks instead of app test runs.

## Proof standards

- Drive the real user path. `verify:foreign`, `verify:publication` and direct SQL may arrange preconditions; the behavior under test comes from a browser action, a request the frontend makes (`verify:visit`), or a webhook delivery (`verify:mail`).
- Capture the action and the resulting state: the screen or response, and the `inspect` delta.
- A step that could not run is not a pass. Proving a feature through a different entry point than the one changed does not count.
- `fail` means the app misbehaved. When a step fails because the feature file is wrong (a renamed button, a changed flow), fix the feature file and drive again. When it fails because the product is wrong, stop driving that feature and report the bug with its evidence; never rewrite the feature file around it.
- `blocked` names its reason: doctor exit 3 for a signed-in step, an unreachable network for a public feed, Standardfeed publication or model call, a sandbox that cannot bind ports or reach Postgres. Fixture feeds and the `verify:publication` publication need no network, so a step on them that misbehaves is a `fail`.

## Report

```
verify-morgenblau: pass | fail | blocked
reason: <one line>
features: <feature files driven>
evidence: .scratch/verify/laravel/<YYYY-MM-DD>-<slug>/
commands: <levers and drives run>
state delta: <inspect before/after summary>
static checks: <commands and results>
```

## Safety

- One instance, one database, one queue worker, one PDS, one fixture server and one account per run, created by `up`, removed by `down`. Runs share no state, so any number can run in parallel. Every listener binds `127.0.0.1`, and the PDS's admin password and JWT secret are fresh per run.
- Never drive the user's own server, database or personal account. A run only creates and drops its own `verify_*` database on the Postgres server.
- Newsletter mail goes only to the instance's own webhook. The app sends outbound mail only for feedback, and only with `FEEDBACK_EMAIL`, which `up` blanks, through the `log` mailer; it has no payments. Its `/admin` page admits only `ADMIN_DIDS`, which a run sets only with `up --admin`.
- Keep secrets out of evidence: never print or copy secret files under `run/`. Account files, the cookie jar, the run secrets, service launch scripts and the browser secret map hold run credentials; `down` removes them. `run/state.json` and `verify:up`'s output are safe metadata. The driver's secret map redacts literal account and app passwords in text output, snapshots and logs; it does not sanitize encoded values, other tokens or binary artifacts. Never reveal a password for a screenshot, and inspect evidence before retaining or sharing it.
- Never kill processes by name; `down` stops only the services or process trees `up` recorded.
- Cleanup never deletes evidence. Evidence never leaves the machine.
