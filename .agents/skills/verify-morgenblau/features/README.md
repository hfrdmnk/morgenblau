# Morgenblau feature map

What Morgenblau does, how a user reaches each feature, and what proves it works. Each file is a recipe for `verify-morgenblau`. Commands run from `app/`: `V` is the binary built with `go build -o /tmp/morgenblau .` and run as `$V verify:<lever>`, `S` is the run's slug, `E` its evidence dir (`dir` in `verify:up`'s output) and `F` its fixture origin (`fixtures.url`). A bare driver command such as `click "…"` or `screenshot --filename=…` runs as `$V verify:browser $S -- <command>`, and a bare method and path such as `GET /sources/feeds --anon` as `$V verify:visit $S <method> <path> …`.

## Baseline

- `$V verify:doctor` exits `0` (or `3`, which blocks every signed-in step).
- A fresh instance for this run: `$V verify:up $S`. Its `base_url` is `http://127.0.0.1:<port>`; a `/path` passed to `verify:browser` expands to it.
- Feed fixtures: on a doctor-exit-0 run, `up` also starts a fixture feed server ([`tools/feed-fixtures.mjs`](../tools/feed-fixtures.mjs)) whose origin, `fixtures.url` in the state, is the only loopback feed source the instance may fetch. Recipes use it instead of public feeds, so their feed steps need no network.
- Signed-in recipes start with `$V verify:login $S`. The signed-in user is the run's own `.test` account, which starts with no subscriptions or saves; `verify:login` prints its DID and handle.
- UI recipes drive the Inertia pages through `verify:browser`. HTTP recipes drive the routes those pages use through `verify:visit`, for exact status and state checks: the page routes and form posts in `routes/*.go`, and the JSON lookups the frontend reads with `api()` (`resources/js/lib/api.ts`), registered under `reader.JSON()` or `/api/`.
- Direct SQL, only to arrange preconditions or read what `inspect` leaves out, goes to the run's own database: `SQL="psql postgres://postgres@127.0.0.1/$(jq -r .database $E/run/state.json)"`, with the server from `app/.env`'s `DATABASE_URL`, then `$SQL -c "…"`. Timestamps are `timestamp` columns, and every owned row has a `user_id`: `(select id from users where did='<did>')`.

## Reading `verify:visit`

- A page route (`inertia.Render` in its handler) prints the page object: assert on `component` and `props`, deferred props included. Every signed-in page shares `auth.user` (`Profile` in `readers/profile.go`: `handle`, `isAdmin`, `newsletterAddress`) and `publicFollowing`.
- A JSON lookup, an `/api/` route, a public feed or a download prints its raw body with its own status.
- A form post (`POST`, `PUT`, `PATCH`, `DELETE` on a page route) redirects back to the last page the jar visited, so visit the page the user would be on first. The page it lands on carries the result in `flash` (`subscribed`, `saved`, `generated`, `importPlan`, `imported`, `newsletterSaveId`, `toast`) and a refusal in `props.errors.<key>`: a validated field, or the field or code of an `actions.Failure` (`not_found`, `upstream_error`, …) with its message. Its status is `200`; the hops are on stderr.
- A newsletter item that is not the reader's, and `web.Abort` on a page route, render the `Error` page with that status (`props.error.status`).
- Signed out, page routes and form posts redirect to `/login` (`Auth/Login`); JSON lookups and `/api/` routes answer `401` `{"code":"unauthenticated",…}`.
- `verify:visit` sends no `X-Timezone`, so the digest and catch-up days it reads are UTC days. The browser sends its own zone (`resources/js/app.tsx`).

## Features

UI and public:

- [Sign in and out](./sign-in.md): `/login`, OAuth sign-in with the run's handle, the dev `Log me in` button, anonymous redirects, the account menu and `Log out`.
- [Public pages](./public-pages.md): `/about`, `/up`, OAuth client metadata, `/__dev/login` availability.
- [Daily digest](./digest.md): `/` and `/?date=`, the header date navigation, the `Digest/Index` and `Entries/Show` page props.
- [From the past week](./catchup.md): `/catchup`, its page props, and the reader's ten-second opens.
- [Private storage switch](./private-storage.md): the lock banner above today's posts, the confirm dialog, and moving a reader's public sources and saves into their space.
- [Entry reader](./entry-reader.md): `/entry/<slug>`, `Load the full article` (extract), newsletter inline assets and `Load images`, `Back to digest`.
- [Subscriptions and Sources](./subscriptions.md): `/sources`, the `Add a source` dialog, the mode selector, resolve, add, edit, remove (PDS writes).
- [Recommendations](./recommendations.md): the `Recommendations` tab on `/sources`, publishing and unpublishing the list, the public `/user/<did>/recommendations` page and OPML, following from another reader's list.
- [Generated feeds](./generated-feeds.md): `Generate a feed` for a page without one, the preview, pointing at a post, blocked sites, the hourly limit, generated-feed health on `/sources`, the public `/feed/<id>` feed and its `/web/<id>` alias, section pages and their aliases, browser-built pages.
- [Command menu](./command-menu.md): `⌘K` on signed-in pages, search, page commands, steps, toggles, actions, `Log out`.
- [Import and export](./import-export.md): `/settings/import` (OPML, YouTube, Skyreader, Glean), `/settings/export`, the import and export routes (PDS writes), the public following list (`/user/<did>/following.opml|json`).

HTTP and background:

- [URL saves](./saves.md): save, tag and unsave a web URL (PDS writes), the saves list, and the Library (`/library`: Recent, Everything, search).
- [Sync jobs](./sync-jobs.md): login sync, manual digest refresh, sync runs, the scheduled feed refresh.

Email:

- [Private newsletters](./newsletters.md): the private address (`auth.user`, `Add a source`, `/settings/general`), delivery through the PostShiba webhook, sources, stop and resume, remote-image consent, moving, saving.

Isolation:

- [Reader isolation](./tenant-isolation.md): a second reader's newsletter data is 404 for the run's account, and anonymous callers get the `/login` redirect or 401.
- [Admin usage](./admin.md): `/admin` for `ADMIN_DIDS` (`up --admin`), 404 for every other reader.

## Unmapped

- OAuth with the production confidential client: only the loopback public client runs on an instance (see [sign-in](./sign-in.md) gotchas).
- Favicon proxy: `GET /api/favicon` in `handlers/favicons`.
- Avatar proxy: `GET /api/avatars/{did}/{cid}` in `handlers/avatars` and `GET /user/{did}/avatar/{cid}` on Recommendations pages (`recommendations.Avatar`), a thumbnail of the profile's avatar blob; run accounts have no avatar.
- Dev styleguide: `/__dev/styleguide`, the `Dev/Styleguide` page (`routes/public.go`, local only).
- Feedback mail: `POST /feedback` in `handlers/feedback` sends mail only with `FEEDBACK_EMAIL`, which `up` blanks.
- Scheduled tasks in `commands/schedule.go` (feed refresh, web-source polls, sweeps, garbage collection): runs start no scheduler, so their feature tests prove them.
