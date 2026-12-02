---
name: verify-morgenblau
description: "Drive the real Morgenblau app like a user to prove a change works or reproduce a bug: an instance with its own ports and SQLite DB, the React UI in a real browser, the JSON API, inbound newsletter SMTP, sync jobs, evidence in .scratch/verify/, outcome pass, fail or blocked. Each run gets its own throwaway PDS, account and local fixture feeds, so runs are parallel-safe, need no network for feeds, and no record lands on a PDS outside the run. Also says which static checks (Go, lint, Bun, sqlc, Linux build) a change needs. Use after any user-facing change, before opening a PR, when asked to verify, reproduce or show proof, and when a feature file in features/ matches the work."
---

# Verify Morgenblau

Prove behavior on a running instance, not only in tests. Pick the feature file in [features/](features/README.md) that matches the change, run the protocol below, and report the outcome. Run the static checks for the change type as well; they do not replace the drive.

Every lever is a subcommand of `.agents/skills/verify-morgenblau/bin/verify` (`V` below). `$V help` lists them with their flags.

Run `$V` from the repo root; it works in `app/`. Source paths in this skill and its feature files, and the static-check commands, are relative to `app/`.

## Doctor

```sh
V=.agents/skills/verify-morgenblau/bin/verify
$V doctor
```

Run it before the first drive and again after anything surprising. Exit `0`: prerequisites are available, including a successful Chrome launch. Exit `3`: Node is too old for the local PDS, so only anonymous surfaces (public pages, auth denial, SMTP ingest, jobs without a session) can be driven; every signed-in step is `blocked` with that reason. Exit `1`: fix what it names first; a missing or outdated `tools/` package (the PDS and the browser driver) is one, with its install command. `.agents/setup` provisions the orb prerequisites; doctor does not prove application behavior.

Runs need no `.env`. `up` boots a throwaway PLC and PDS from [`tools/boot.mjs`](tools/boot.mjs) (`@atproto/dev-env`, pinned with the browser driver in `tools/package.json`), creates one `.test` account on it, starts the fixture feed server from [`tools/feed-fixtures.mjs`](tools/feed-fixtures.mjs), and starts the server from the run dir with fresh secrets pointed at that account; `down` deletes all of it.

The skill and its harness are plain shell and Node, so Amp and Claude Code drive them the same way; only process supervision differs (below).

A sandboxed shell may be unable to bind ports or run `node`; rerun the helper outside the sandbox before calling the run `blocked`.

## Levers

| Need | Command |
|---|---|
| Isolated instance: own HTTP, SMTP, Vite, PLC, PDS and fixture feed ports, fresh migrated DB, own account | `$V up <slug>` (`--admin` puts the account in `ADMIN_DIDS`) (prints state JSON: `base_url`, `smtp`, `pds` with the account's `handle`, and `fixtures` with `url` and `decoy_url`; `pds` and `fixtures` are `null` when doctor exits `3`) |
| Sign in as the run's account (API cookie jar) and wait for the login sync | `$V login <slug>` (dev login) or `$V oauth <slug>` (real OAuth through the run's PDS) |
| Call the API as that user, or anonymously | `$V api <slug> GET /api/digest --out digest` (`--data JSON`, `--anon`) |
| Read state as JSON | `$V inspect <slug> --out inspect-before` |
| Browser | `$V browser <slug> <playwright-cli command>`; `$V browser <slug> --help` for the driver's commands |
| Deliver a newsletter to the instance | `$V mail <slug> -to <address>` (`-eml FILE` for your own message) |
| Arrange a second reader with a newsletter address | `$V foreign <slug>` |
| Clean up this run | `$V down <slug>` (`--dry-run` first when unsure) |
| List runs and whether their server is still alive | `$V status` |
| Sweep runs left behind: a recorded process died, or started over `STALE_HOURS` ago (`bin/verify`); other agents' live runs stay up | `$V stale` (`--dry-run` lists them) |

The instance runs the working tree with `APP_ENV=local`, its own PDS and `DEV_LOGIN_ENABLED` unless doctor exits `3`, the global feed refresher off (`--fetch-minutes N` turns it on), and newsletters on `newsletter.localhost`. `PLC_URL`, the loopback PDS and `FEED_FIXTURE_ORIGIN` are local-only exceptions: `loadLocalNetwork` and the local block in `NewServer` (`internal/server/`) own them, and they apply only beside a run's `PLC_URL` under `APP_ENV=local`. The fixture origin is the one loopback port feed fetching and discovery may reach. The decoy beside it serves a valid feed on a port the instance is never told, so negative proofs can show that other loopback ports and redirects off the fixture origin stay blocked. `curl -X POST <fixtures.url>/control/toggle/down` (or `up`) flips `/feeds/toggle.xml` between `503` and a valid feed for failure-and-recovery recipes. `/control/hold/on` makes `/feeds/held.xml` wait until `/control/hold/off` (release within 30 seconds, the fetch timeout), so a fetch job stays in flight; arm it after the add-source preview, which fetches the feed too. It never touches `./data/morgenblau.db`, `.env` or a server the user already runs on `:8000`. `up` sets only the variables it names; every other variable reaches the instance from the environment it starts in, which in an orb is the supervised service's environment with the orb's secrets. That is deliberate: an `ANTHROPIC_API_KEY` there turns on the generator's model steps, which spend on that key ([generated-feeds](features/generated-feeds.md)). Unrelated tokens such as `FLY_API_TOKEN` reach the process too, though the app reads none of them; never dump the process environment into evidence.

In an Amp orb, `start_process` in `bin/verify` supervises the PDS, the fixture server, Vite and the backend; `process_status` reads service liveness from systemd, so a restarted service's old PID cannot make it stale. The PDS is the exception: dev-env keeps its PLC in memory, so a restarted PDS has lost the account. `pds_restarted` (`bin/verify`) detects it, `api`, `login`, `oauth` and `browser` then stop with the reason, `status` shows `pds_alive: restarted`, and `stale` reclaims the run. Service logs append across restarts, so `pds.log` keeps why it exited. Unavailable supervisor status is `unknown`; `stale` reports `blocked` and preserves that run. Elsewhere it checks ordinary process identity. A `starting` run belongs to its recorded startup process; `stale` reclaims it when that owner is gone, never while startup is still live. Slug reservation is atomic. Use a unique feature-prefixed slug for every concurrent attempt.

In the browser, sign in the way a user does: open `/login` and click `Log me in` (`$V browser <slug> click "getByRole('button', { name: 'Log me in' })"`). The browser and `$V login` share the server's single dev session, so logging out in one logs out both. For real OAuth, type the run's handle (`pds.handle`) on `/login`, click `Continue`, put the password in with `$V browser <slug> fill-password <target>`, and click `Sign in` and `Authorize`; [sign-in](features/sign-in.md) has the steps. `open` installs the harness-owned secret map from `run/playwright.config.json`; `fill-password` passes only its secret key, never the password in argv. Target elements by role and accessible name, then label; read the page with `snapshot` or `find`. Use a snapshot ref only for a control without an accessible name, never class names or DOM position. Browser sessions are not supervised: after a lost session, reopen and authenticate again; application-service supervision does not prove browser continuity.

`$V browser` runs without a prompt, so it passes only the page-level commands in `BROWSER_COMMANDS` (`bin/verify`) and refuses the rest with exit `2` and a one-line reason. `open`, `goto` and `tab-new` take only this run's instance (pass a `/path`). Options that repoint the driver (`--config`, `--profile`, `--browser` and the like), a second session (`-s`) and `run-code` are refused. Every `--filename` and every `upload` file must resolve inside the evidence dir and outside `run/`; relative names resolve from the evidence dir. Page JavaScript goes through `eval`, and waiting for a navigation is a repeated `eval "() => location.href" --raw`. Snapshots, console logs and downloads land in `$E/.playwright-cli/`.

## Protocol

1. `$V stale`, then `$V doctor`.
2. `$V up <slug>`, with the slug named after the feature file. The evidence dir is `.scratch/verify/<YYYY-MM-DD>-<slug>/`; call it `E`.
3. For signed-in features, `$V login <slug>`, or `$V oauth <slug>` when the change touches sign-in or sessions.
4. `$V inspect <slug> --out inspect-before`.
5. Follow the feature file through its user path. After an action that dispatches a job, wait until `$V api <slug> GET /api/jobs/active` returns `null`, then assert.
6. Capture the evidence the feature file names, then `$V inspect <slug> --out inspect-after` and compare: `diff <(jq -S .counts $E/inspect-before.json) <(jq -S .counts $E/inspect-after.json)`.
7. Run the feature file's negative proofs.
8. `$V down <slug>`. It closes the browser session, stops the processes `up` started (the PDS included) and removes the run DB, the PDS data and the account. Confirm `E` still holds the evidence.
9. Report.

A failed or abandoned attempt still runs step 8.

## Driving app-laravel

`app-laravel/` (the Laravel for Go port) has the same levers as `laravel verify:*` console commands in `app-laravel/commands/verify*.go`. They are registered only when `APP_ENV=local` (`commands.RegisterLocal`), so a production binary does not have them. Run them from `app-laravel/`. Where the `laravel` CLI is missing, build once with `go build -o /tmp/morgenblau .` and run `/tmp/morgenblau verify:<lever>` from `app-laravel/`. Do not use `go run .`, which turns every non-zero exit into `1`. `laravel help verify:<lever>` gives each lever's flags. The exit codes (`0`, `1`, `2` for refusals and usage, `3` for no local PDS), the protocol, the proof standards and the safety rules above all apply. Where this section differs, it wins.

| Need | Command |
|---|---|
| Prerequisites (adds Postgres and `public/build`) | `laravel verify:doctor` |
| Isolated instance | `laravel verify:up <slug> [--admin]` prints state JSON: `base_url`, `database`, `pds` with `handle` and `did`, `fixtures` with `url` and `decoy_url` |
| Sign in, then wait for the login sync | `laravel verify:login <slug>` (dev login) or `laravel verify:oauth <slug>` |
| Wait for background work | `laravel verify:wait <slug> [--timeout 120]` waits for no pending or running `sync_runs` and no due `jobs`. It replaces polling `/api/jobs/active` |
| Visit a page as the user's browser does | `laravel verify:visit <slug> GET /sources --out sources` (`--data JSON`, `--anon`) |
| Read state as JSON | `laravel verify:inspect <slug> --out inspect-before` |
| Deliver a newsletter | `laravel verify:mail <slug> --to <address>` (`--eml FILE`, `--from`, `--subject`) |
| Second reader with a newsletter address | `laravel verify:foreign <slug>` |
| Browser | `laravel verify:browser <slug> -- <playwright-cli command>`; the `--` keeps the driver's options away from Laravel's parser |
| Clean up, list, sweep | `laravel verify:down <slug> [--dry-run]`, `laravel verify:status`, `laravel verify:stale [--dry-run]` |

What differs from `bin/verify`:

- Evidence lands in `.scratch/verify/laravel/<YYYY-MM-DD>-<slug>/`, so `bin/verify stale` never sweeps an `app-laravel` run and `verify:stale` never sweeps an `app/` run. Both share the port lock and see each other's claimed ports.
- `up` creates a Postgres database `verify_<hash>_<slug>` on the server in `app-laravel/.env`'s `DATABASE_URL`, runs `migrate --force` on it, and starts the PDS, the fixture server, the server (`serve`) and a queue worker (`queue:work`) as supervised services. The app reads sync, fetch and newsletter work from the queue, so the worker is required. There is no Vite dev server and no SMTP receiver. The instance serves the built `public/build`, so run `bun run build` after frontend changes. It runs from the run dir with `APP_BASE_PATH` pointing at a copy of `public/` made of symlinks, so it never reads `.env` or a `public/hot` file. The run gets a fresh `APP_KEY`, OAuth key and `POSTSHIBA_WEBHOOK_SECRET`. `--fetch-minutes` is gone: feed refresh is a scheduled task, and runs start no scheduler.
- `visit` replaces `api`. It reads the Inertia version from the page's HTML: the path itself for a `GET`, and the last page visited for a write, which it also sends as the `Referer`. It then sends the Inertia request with the `X-XSRF-TOKEN` from the cookie jar, follows redirects as the client does, loads deferred props, and prints the page object. A plain route prints its raw body. An `inertia.Location` answer prints `{"location": ...}` with status `409`. Each redirect appears on stderr beside `status:`.
- `inspect` reads Postgres. Its keys use the new table names (`subscriptions`, `saves`) and add `users`, `sync_runs`, `jobs` and `failed_jobs` counts and a `sync_runs` list. Each `newsletter_messages.entry_slug` comes from the `slug` column.
- `mail` runs the run's own binary's `newsletter:send` against the webhook, then waits like `wait`.
- The browser session is named `laravel-<slug>`. The browser and the cookie jar keep separate Laravel sessions, so sign in in each one you drive.

## Reproduce a bug

Run the same protocol with the report's steps in place of the feature file's user path, starting from the nearest feature file. A reproduction ends `fail` with evidence of the misbehavior; when the steps behave correctly, the outcome is `pass` and the report names what was tried. After the fix, drive the same steps again for the `pass`.

## Static checks by change type

`Makefile`, `frontend/package.json` and `.github/workflows/ci.yml` own the commands; read them there. Pick by what changed and report actual results:

- **Go, while working:** the focused package and test (`go test ./internal/<pkg> -run <Test> -count=1`). **Finishing Go work:** the full Go suite, `go vet ./...` and `golangci-lint run ./...` (every Go build needs a built `frontend/dist`, which the app embeds); for concurrency changes make `make test-race` the final full run instead.
- **Frontend:** the relevant test files while working; finish with the Bun `test`, `lint` and `build` scripts (the build runs the TypeScript check) and `bun fmt` from `frontend/`. `frontend/AGENTS.md` owns the per-branch `doctor` rule.
- **Embedded app or deploy build:** `make build-linux` (it already builds the frontend; do not build twice).
- **Schema or queries:** `make sqlc`, read the regenerated diff, run the affected storage tests against real temporary SQLite. Migrations are tried on a disposable DB (`$V up` gives you one), never on `./data`.
- **Verification harness:** `bash ../.agents/skills/verify-morgenblau/tools/test-harness.sh` (it starts the fixture server on spare loopback ports, so it needs `node`), plus a disposable live drive through the changed lever. Browser redaction changes also run that script with `test_live_browser_redacts_password`, and `oauth` or `tools/package.json` changes with `test_live_oauth_signs_in`; each starts and cleans up its own instance and retains safe proof under `.scratch/verify/`. CI runs only the shell regression suite without starting servers.
- **Always:** `git diff --check` and a read of the final diff, new files included. Docs-only changes need content, link and format checks instead of app test runs.

## Proof standards

- Drive the real user path. `$V foreign` and direct SQL may arrange preconditions; the behavior under test comes from a browser action, an API call the frontend makes, or an SMTP delivery.
- Capture the action and the resulting state: the screen or response, and the `inspect` delta.
- A step that could not run is not a pass. Proving a feature through a different entry point than the one changed does not count.
- `fail` means the app misbehaved. When a step fails because the feature file is wrong (a renamed button, a changed flow), fix the feature file and drive again. When it fails because the product is wrong, stop driving that feature and report the bug with its evidence; never rewrite the feature file around it.
- `blocked` names its reason: doctor exit 3 for a signed-in step, an unreachable network for a public feed, Standardfeed publication or model call, a sandbox that cannot bind ports. Fixture feeds need no network, so a fixture step that misbehaves is a `fail`.

## Report

```
verify-morgenblau: pass | fail | blocked
reason: <one line>
features: <feature files driven>
evidence: .scratch/verify/<YYYY-MM-DD>-<slug>/
commands: <levers and drives run>
state delta: <inspect before/after summary>
static checks: <commands and results>
```

## Safety

- One instance, one DB, one PDS, one fixture server and one account per run, created by `up`, removed by `down`. Runs share no state, so any number can run in parallel. Every listener binds `127.0.0.1`, and the PDS's admin password and JWT secret are fresh per run.
- Never drive the user's own server, database or personal account.
- Newsletter mail goes only to the instance's `127.0.0.1` SMTP port. The app sends outbound mail only for feedback, and only with `FEEDBACK_EMAIL` set, which `up` leaves unset; it has no payments. Its `/admin` pages admit only `ADMIN_DIDS`, which a run sets only with `up --admin`.
- Keep secrets out of evidence: never print or copy secret files under `run/`. Account files, cookie jars, service launch scripts and the browser secret map hold run credentials; `down` removes them. The harness's `state.json` output is safe metadata. The driver's secret map redacts literal account/app passwords in text output, snapshots and logs; it does not sanitize encoded values, other tokens or binary artifacts. Never reveal a password for a screenshot, and inspect evidence before retaining or sharing it.
- Never kill processes by name; `down` stops only the services or process ids `up` recorded.
- Cleanup never deletes evidence. Evidence never leaves the machine.
