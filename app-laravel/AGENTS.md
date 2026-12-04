# Laravel for Go Application

This is a full-stack Laravel for Go application with an Inertia + React + TypeScript + Tailwind frontend.

## Project Layout

- `bootstrap/app.go` — Application options (`bootstrap.Options()`), routes, middleware, database drivers, migrations, seeders, commands, schedule, listeners, jobs, and services.
- `routes/` — Route definitions (`web.go`, `api.go`, `channels.go`).
- `handlers/` — Request handler packages organized by resource.
- `models/` — Database models (and `CurrentUser`).
- `services/` — Application services built in `services.New` and accessed via `services.From(ctx)`.
- `commands/` — Console commands and scheduled tasks.
- `jobs/` — Queued jobs.
- `events/` & `listeners/` — Application events and listeners.
- `database/` — Migrations, seeders, and factories.
- `resources/js/pages/` — Inertia React page components.
- `tests/feature/` — Feature and direct component tests using `tests.New(t)`.

## Commands

- Run tests: `go test ./...` (filter by name, e.g. `go test ./tests/feature -run Posts`)
- Run app commands: `laravel <command>` (e.g. `laravel route:list`, `laravel list`, `laravel migrate`), or `go run . <command>` if the `laravel` CLI is not installed
- Vet Go: `go vet ./...`
- Format Go: `gofmt -w .`
- Typecheck frontend: `bun check`
- Test frontend: `bun run test`
- Lint/format frontend: `bun run lint` / `bun fmt --check .` (`bun fmt .` to fix)
- Build frontend assets: `bun run build`

## Conventions

- Check the installed framework docs first. Never guess Laravel for Go APIs from Laravel PHP or other Go frameworks—use the `writing-laravel-go-apps` skill to locate and read the exact Markdown docs for the installed `go.laravel.com` version.
- Check sibling files before adding new code and match the application's existing patterns. Be disciplined about creating new folders—organize cleanly by domain, keep a model's authorization policy alongside the model (or in `policies/` if the project uses one), and group small sets of events or listeners together rather than splitting every type into its own file.
- Keep handlers lean and resource-oriented, using standard CRUD actions (`Index`, `Show`, `Create`, `Store`, `Edit`, `Update`, `Destroy`). When an operation doesn't fit those verbs, create a focused sub-resource handler package rather than adding custom verb functions to an existing resource.
- Write expressive, direct, idiomatic Go. Favor clear domain names, short cohesive functions, and shallow structure over layers of indirection (no speculative repositories or abstract wrappers). Use comments sparingly—only for a non-obvious *why*, never to narrate what the code does.
- Keep tests straightforward and focused on app behavior. Write HTTP feature tests (`client.Get`, `client.Post`, etc.) with subsystem fakes (`queuetest.New`, `mailtest.New`, etc.), and test jobs, listeners, and scheduled logic directly in their own test files. Verify changes with real tests rather than throwaway scripts, and do not test framework behavior itself.

## Skills

Load the relevant skill under `.agents/skills/` when working on these areas:

- `writing-laravel-go-apps` — Locating version-matched framework docs, application structure, resource handlers, action functions, and Go style.
- `database-and-models` — Models, queries, relationships, forward-only migrations, schema builder, and factories.
- `validation-and-input` — Typed request bodies (`r.Validate`), query structs (`r.Query`), `validation.For` rules, and custom rules.
- `auth-and-authorization` — Session/request authentication, `models.CurrentUser`, `auth.Ability` policies, and permission checks.
- `queues-and-workflows` — Queued jobs, durable workflows, events, listeners, and scheduled tasks.
- `testing-laravel-go-apps` — Writing feature tests, database/factory/seeder setup, faking subsystems, and testing jobs and scheduled code directly.
- `inertia-frontend` — Building Inertia v3 + React + TypeScript pages, forms, shared props, and Vite Plus assets.
- `upgrading-laravel-go` — Upgrading `go.laravel.com` to a new release, applying its upgrade guide, and verifying the build and tests.

# Morgenblau on Laravel for Go

This directory is the port of `app/` (Go + sqlc + React SPA) to Laravel for Go. `app/` stays the behavioural reference until the port is accepted and `app/` is deleted. The root `SPEC.md` owns product rules; `LAWS.md` here owns the app's invariants and how each is enforced.

## Parity

- Behaviour is ported, not redesigned: read the `app/` code and tests for a feature before writing it here, and keep its observable behaviour, copy and edge cases. The `verify-morgenblau` feature files in `.agents/skills/verify-morgenblau/features/` describe what users see.
- What may change: the JSON API becomes Inertia pages and form posts, sqlc becomes models and the query builder, the in-process job tracker becomes queued jobs, the SQLite schema becomes the Postgres schema in `database/migrations/`. Everything else is kept.
- Byte-compatible surfaces (an external client reads them): `/user/{did}/following.{json,opml}`, `/oauth-client-metadata.json`, `/oauth-jwks.json`, `/feed/{id}` and `/web/{id}`, OPML export, `POST /webhooks/postshiba`. Their bodies match `app/` byte for byte; the framework's `X-Content-Type-Options`, `X-Frame-Options` and `X-Request-Id` headers on them stay. Plain non-Inertia routes, not JSON APIs: the image, favicon, avatar and newsletter-asset proxies.
- Dropped on purpose: the built-in SMTP receiver and its ACME certificates (newsletters arrive only through the PostShiba webhook; outbound feedback mail goes through the `smtp` mailer in `mails/smtp.go`, since Laravel for Go ships no SMTP mailer), Litestream, Fly, `SESSION_COOKIE_KEY`, `SESSION_STORE_KEYS` (Laravel's session and `APP_KEY` replace them).

## Layout

- Framework layout as above. Libraries without database access sit at the root unchanged from `app/internal/`: `atidentity`, `atprepo`, `atsession` (was `session`), `atxrpc`, `backoff`, `claude`, `favicon`, `feedfinder`, `fetcher`, `lexicon`, `oauth/*`, `postkey`, `profiles` (was `cache/profiles`), `safehttp`, `sitesection`, `socialspec`, `standardfeed`, `tags`, `webfeed`, `youtube`. Change them only when the port needs it.
- Each route area registers in its own `routes/<area>.go` function, called from `routes/web.go`. Handlers live in `handlers/<resource>`; multi-step domain operations in `actions/<domain>.go`; queued work in `jobs/`; services built once in `services/services.go`.

## Identity and the PDS

- `users.did` is the reader's identity; every owned row has `user_id`. `models.CurrentUser(r)` is the signed-in reader. `atsession.From(r)` is their PDS session (OAuth or dev password session), resumed per request by the account middleware; it is nil for guests and in queued jobs, which resume it themselves from the user's stored OAuth session.
- Admins are `ADMIN_DIDS`; the alpha allowlist is `ALPHA_ENABLED` + `ALPHA_ALLOWED_DIDS`. Both keep `app/`'s semantics, including 404 for non-admins on admin paths.

## Database

- Postgres everywhere: dev, tests (`laraveltest.RefreshDatabase`) and production on Laravel Cloud. Models and the query builder; `db.Select`/`db.Exec` with bound `?` parameters only where the builder cannot express a query.
- Timestamps are `timestamp` columns read as `time.Time`; an undated feed entry has `published_at` NULL (was `''`). Tags are JSONB arrays. Encrypted material uses `crypt.Encrypted[T]` fields on `text` columns.
- Migrations are forward-only and unshipped until the cutover: edit the files in `database/migrations/` freely and run `laravel migrate:fresh` locally.

## Code rules carried over from `app/`

- Red-Green TDD for Go. Feature tests in `tests/feature/` through the real routes, factories in `database/factories/`.
- No comments in Go or TypeScript you write: make the code say it, encode rules as tests, put reasons in commit messages. A note about something outside our control stays only with a link to the upstream issue or docs. Framework-generated files are exempt.
- SSRF: every attacker-influenced URL goes through `safehttp` or `atidentity`. Never fetch with `http.DefaultClient` or Laravel's `httpclient` without the guarded transport.
- Fixtures: `example.com` subdomains, `*.example` handles, invented DIDs (root `AGENTS.md`).

## Frontend

- Bun owns installs (`bun install`, `bun run <script>`); never npm. Inertia v3 + React in `resources/js/`, pages in `resources/js/pages/<Area>/<Page>.tsx`. The design system, components, icons and ESLint rules come over from `app/frontend/` unchanged; `app/frontend/AGENTS.md` applies to `resources/js/` with `src/` read as `resources/js/` and `src/index.css` as `resources/css/app.css`.
- `resources/js/app.tsx` resolves pages and wraps each in `AppRoot` (command menu, toaster, flash toasts) and, unless the page is in `PAGES_WITHOUT_SHELL`, `AppShell`. Navigate with `Link` from `@/components/ui/link` or `navigate` from `useAppLocation()`, never Inertia's `Link` or `router.visit` directly: they carry the settings return state and keep a page mounted when the next visit renders the same component.
- Component tests render inside Inertia with `renderPage` from `resources/js/test/inertia.tsx`; its fake server records every visit in `visits`.

### How a page gets its data

Until its handler is ported, a page still loads through `api()` and its hooks. Porting a handler moves that page to these rules and deletes the `/api` reads and hooks it no longer uses:

- Props: the handler renders `inertia.Render("<Area>/<Page>", inertia.Props{...})` (or `inertia.RenderPage` with a struct) and the page types its props to match, route parameters included (`Entries/Show` takes `slug`). Slow props go through `inertia.Defer`, and the page keeps its `Skeleton` while the prop is `undefined`. Shared props are typed in `resources/js/types/inertia.d.ts`; `useAppProfile()` reads `auth.user`.
- Forms: Inertia `<Form action method>`, or `useForm` when the code needs the values, posting to a web route whose handler validates with `r.Validate` (`web.Invalid` for later checks) and redirects back. Buttons and command-menu steps that change data call `router.post`/`patch`/`delete` with `preserveScroll: true` and `only` naming the props that change. A redirect to another site is `inertia.Location`.
- Polling: where `app/` polled `/api/jobs/active` or refetched on an interval, the page calls `usePoll(ms, { only: [...] })`, started and stopped with `autoStart: false` while a job runs, or `router.reload({ only: [...] })` after an event.
- Flash: a handler that wants a confirmation toast calls `inertia.Flash(r, "toast", "...")` before its redirect; `AppRoot` shows `flash.toast` as a sonner success toast. Add other flash keys to `flashDataType` in `resources/js/types/inertia.d.ts` before using them.

## Scale to zero

Production runs on Laravel Cloud with scale to zero, and Cloud wakes the app for every scheduled task. Every task in `commands/schedule.go` runs on `commands.WakeCron` with `OnOneRunner`; never schedule anything more often. Work that used to run in a background goroutine or a per-minute poll (feed refresh, generated-feed polls, the newsletter processor, sweeps, GC) runs either on that tick or as a queued job dispatched by the request that creates the work.

## PDS writes (law 1)

`pds.Gate` wraps `atprepo.SessionWriter` and refuses a second commit within one budget; `pds.OneCommitPerRequest` is the route middleware that grants the budget, and `pds.WithBudgetOf` grants a bulk import one commit per source. Every write to `subscriptions` or `saves` outside the sync engine runs as the mirror closure of `pds.CommitThenMirror`, which reports a committed write as success even when the mirror fails and dispatches `events.ReaderNeedsSync{Trigger: events.SyncRepair}`.

## Cross-area events

Areas talk through `events/`: `ReaderSignedIn` and `ReaderEntered` (account), `ReaderNeedsSync` (any area that needs a reconciliation). The sync area registers their listeners in `listeners.All`. Dispatching an event nobody listens to yet is a no-op, so an area can depend on another through an event before that area lands.

`FeedNeedsFetch` asks sync to fetch one feed for a reader (adding a source). Its dispatcher first creates a pending `models.SyncRun` of kind `fetch_feed` and passes its ID, so the page can poll that run at once. `sync_runs` replaces app/'s in-memory job tracker: the sync area writes its status, and any page reads it.
