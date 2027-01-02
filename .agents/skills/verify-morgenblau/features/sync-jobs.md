# Sync jobs

Background work that keeps the local reading index in step with the PDS and the feeds. Signing in starts a sync that reconciles subscriptions and saves from the PDS and fetches their feeds. A reader can refresh the digest by hand. A scheduled task re-fetches every followed feed that is due, and another deletes feeds and web sources nobody has followed for 30 days. Newsletter receipts are processed by their own jobs (see [newsletters](./newsletters.md)).

Help article: none

## Sub-features

- `login-sync` signing in dispatches `ReaderSignedIn`, whose listener creates a `sync_user` sync run with trigger `login` and queues the sync (`events/`, `listeners/`, `syncengine/`). `sync_runs` holds every run's `kind`, `trigger` and `status` (`pending`, `running`, `done`, `failed`); `inspect` lists them and `verify:wait` waits for them.
- `manual-refresh` `POST /digest/refresh` (`handlers/digestrefreshes`) starts a `sync_user` run with trigger `manual` and flashes the toast `Refreshing your sources`.
- `fetch-runs` adding a source creates a pending `fetch_feed` run before it dispatches `FeedNeedsFetch`, so the page can poll it at once; `/sources` and `/settings/import` read the count of unfinished ones as `pendingFetches` (`PendingFetches` in `actions/sources.go`).
- `digest-flag` `GET /`'s deferred `digest` reports `hasActiveJob` true while a sync runs (`actions.ActiveRun`).
- `scheduled-refresh` `refresh-due-feeds` (`syncengine.RefreshDueFeeds`) and `sweep-unfollowed-feeds` run on `WakeCron` (`commands/schedule.go`). They are not sync runs.

## How to reach it

- Sign in (`$V verify:login $S` or the `Log me in` button).
- HTTP: `POST /digest/refresh`, `GET /` (`hasActiveJob`), `GET /sources` (`pendingFetches`).
- State: `$V verify:inspect $S` (`sync_runs`, `jobs`, `failed_jobs`) and `$V verify:wait $S`.

## Drive and prove

Preconditions:

- Doctor exit `0`. `$V verify:inspect $S --out inspect-before` before login.

- **Login sync.** `$V verify:login $S` waits for the work to finish. `$V verify:inspect $S --out inspect-after-login`: `subscriptions` and `saves` now mirror the run account's PDS records (none on a fresh run) (compare them with `GET /sources/feeds` and `GET /saves`), and `sync_runs` lists a `sync_user` run with trigger `login` and status `done`.
- **Manual refresh.** Add several fixture feeds first (`POST /sources`, the fixture feeds from [subscriptions](./subscriptions.md)) and `$V verify:wait $S`. `GET /`, then `POST /digest/refresh --out refresh`: `flash.toast` `Refreshing your sources`. A `verify:visit` write first loads the last page as a document for its Inertia version, an app entry that starts a `sync_user` run with trigger `login`, and the refresh joins that run instead of creating its own. So take the `manual` run from the browser: sign in with `Log me in`, `$V verify:wait $S`, then run `Refresh sources` from the [command menu](./command-menu.md). Right after, `$V verify:inspect $S --out active-running` lists a `sync_user` run with trigger `manual` as `pending` or `running`, and `GET / --out digest-running` has `props.digest.hasActiveJob` true. An uncaught `running` is a missed capture, not a fail. `$V verify:wait $S > $E/wait.json`: `active_sync_runs` 0, and `inspect` shows that run `done` or `failed`.
- **Pending fetches.** `curl -X POST $F/control/hold/on`, then `POST /sources --data '{"feedUrl":"'$F'/feeds/held.xml"}'`: `GET /sources --out sources-pending` and `GET /settings/import` report `props.pendingFetches` 1. `curl -X POST $F/control/hold/off` and `$V verify:wait $S`: `0`.
- **Scheduled refresh.** Runs start no scheduler and no lever runs a scheduled task, so a drive cannot reach it. `tests/feature/sync/scheduled_test.go` proves it; name that test in the report.
- **Negative.** `POST /digest/refresh --anon` redirects to `/login` and adds no sync run.

## Evidence

- `inspect-before.json`, `inspect-after-login.json`, `active-running.json`
- `refresh.json`, `digest-running.json`, `wait.json`
- `worker.log` (kept by `down`)

## Gotchas

- A fresh run's account has no subscriptions, so the login sync reconciles empty tables and proves no feed fetch. Add a feed (see [subscriptions](./subscriptions.md)) before the manual refresh when the fetch matters.
- Fixture feed fetches stay on the run's fixture server; other feeds reach the public internet. Individual feed failures do not fail the sync (LAWS.md, law 2); read the run's status, not the fetch log.
- `verify:wait` ignores a `pending` or `running` run untouched for ten minutes, and `failed_jobs` in its output counts jobs that gave up: check it after a wait that returned early.
