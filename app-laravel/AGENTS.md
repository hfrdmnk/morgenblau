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
- Typecheck frontend: `npm run types:check`
- Lint/format frontend: `npm run check` / `npm run check:fix`
- Build frontend assets: `npm run build` (or `npm run build:ssr` for SSR)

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

# Morgenblau on Laravel for Go

This directory is the port of `app/` (Go + sqlc + React SPA) to Laravel for Go. `app/` stays the behavioural reference until the port is accepted and `app/` is deleted. The root `SPEC.md` owns product rules; `LAWS.md` here owns the app's invariants and how each is enforced.

## Parity

- Behaviour is ported, not redesigned: read the `app/` code and tests for a feature before writing it here, and keep its observable behaviour, copy and edge cases. The `verify-morgenblau` feature files in `.agents/skills/verify-morgenblau/features/` describe what users see.
- What may change: the JSON API becomes Inertia pages and form posts, sqlc becomes models and the query builder, the in-process job tracker becomes queued jobs, the SQLite schema becomes the Postgres schema in `database/migrations/`. Everything else is kept.
- Byte-compatible surfaces (an external client reads them): `/user/{did}/following.{json,opml}`, `/oauth-client-metadata.json`, `/oauth-jwks.json`, `/feed/{id}` and `/web/{id}`, OPML export, `POST /webhooks/postshiba`. Plain non-Inertia routes, not JSON APIs: the image, favicon, avatar and newsletter-asset proxies.
- Dropped on purpose: the built-in SMTP receiver and its ACME certificates (newsletters arrive only through the PostShiba webhook), Litestream, Fly, `SESSION_COOKIE_KEY`, `SESSION_STORE_KEYS` (Laravel's session and `APP_KEY` replace them).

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

- Bun owns installs (`bun install`, `bun run <script>`); never npm. Inertia v3 + React in `resources/js/`, pages in `resources/js/pages/<Area>/<Page>.tsx`. The design system, components, icons and ESLint rules come over from `app/frontend/` unchanged; `app/frontend/AGENTS.md` applies to `resources/js/` with `src/` read as `resources/js/`.
