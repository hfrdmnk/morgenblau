# Admin usage

Operators listed in `ADMIN_DIDS` open `/admin`: an `Admin only` banner over the usual app chrome, totals for people and for regular, generated and newsletter sources, then one row per account with its counts and last session time. Everyone else gets a 404 on `/admin`, the same answer as a route that does not exist. `readers.Admin` in `readers/readers.go` owns admission; `SPEC.md` (Identity and Sessions) owns the rule.

Help article: none

## Sub-features

- `usage` `GET /admin` renders `Admin/Index` (`handlers/usage`, `resources/js/pages/Admin/Index.tsx`) with the deferred `usage` `{totals, people}` (`actions/usage.go`); a subscription on this server's own `/feed/<id>` (or the legacy `/web/<id>`) counts as generated, any other as regular, active newsletter sources as newsletters. The last session time is the newest `oauth_sessions` row of the account.
- `menu` the account menu lists `Admin` only when the shared `auth.user.isAdmin` is true.
- `hidden` a signed-in reader outside `ADMIN_DIDS` gets 404 for the page; anonymous visitors get the `/login` redirect.

## Drive and prove

Preconditions: two instances, `$V verify:up <slug> --admin` (the run account is in `ADMIN_DIDS`) and a plain `$V verify:up <slug2>`. On the admin run add `$F/feeds/valid.xml` with `$V verify:visit <slug> POST /sources --data '{"feedUrl":"'$F'/feeds/valid.xml"}'`, deliver to the account's address (`auth.user.newsletterAddress` on any page, `$V verify:mail <slug> --to <address>`), and add `$V verify:foreign <slug>` with mail of its own. A generated subscription must go through the PDS like any other: insert a `web_sources` row (see [generated feeds](./generated-feeds.md)), then `POST /sources` with `<base_url>/feed/<id>`. A row written only to the database is removed by the next sign-in's reconciliation.

- **Usage.** `$V verify:oauth <slug>`, then `$V verify:visit <slug> GET /admin --out admin-usage`: `component` `Admin/Index`, and each account's counts in `props.usage` match what was added. In the browser, `/admin` at 1280×900 and 390×844 with no horizontal overflow (`admin-desktop.png`, `admin-mobile.png`); the account menu shows `Admin` (`admin-account-menu.png`).
- **Negative.** On the plain run after `$V verify:login <slug2>`, `$V verify:visit <slug2> GET /admin --out admin-denied` answers `404` (the `Error` page), any page has `props.auth.user.isAdmin` false, and the account menu has no `Admin`. `GET /admin --anon` redirects to `/login`.
