# Public pages

Pages and endpoints any visitor or infrastructure can reach without a session: the about page, the health checks, and the OAuth client documents an authorization server fetches.

Help article: none

## Sub-features

- `about` `/about` is a server-rendered page describing Morgenblau (`handlers/about`, `resources/views/about.html`).
- `health` `/up` is the framework's health check (`Routes.Health` in `bootstrap/app.go`): `200` before any middleware runs, and what `verify:up` waits for. Laravel Cloud probes it.
- `web-feed` `GET /feed/<id>`, and its legacy alias `GET /web/<id>`, serve a generated feed as RSS without a session, so other feed readers can follow it too; an unknown id is `404` ([generated-feeds](./generated-feeds.md)).
- `oauth-metadata` `/oauth-client-metadata.json`, `/oauth-import-client-metadata.json` and `/oauth-jwks.json` serve the OAuth client documents (`handlers/oauthclient`).
- `dev-routes-local-only` `/__dev/*` is served only when `APP_ENV=local`; `/__dev/login` also needs `DEV_LOGIN_ENABLED=true` and a valid account (`DevLoginEnabled` in `handlers/sessions`, `LoadDevConfig` in `atsession/dev.go`), which `up` creates on the run's PDS.

## How to reach it

- Browser or HTTP: `/about`, `/up`, `/feed/<id>`, `/web/<id>`, `/oauth-client-metadata.json`, `/oauth-import-client-metadata.json`, `/oauth-jwks.json` (`routes/bare.go`, `routes/public.go`).

## Drive and prove

Preconditions:

- Instance up. No login.

- **About.** `$V verify:visit $S GET /about --anon --out about`: `200`, HTML with `<h1>Morgenblau</h1>`. `$V verify:browser $S -- open /about` and `screenshot --filename=about.png`.
- **Health.** `GET /up --anon --out up`: `200`.
- **OAuth documents.** `GET /oauth-client-metadata.json --anon --out client-metadata` and `GET /oauth-jwks.json --anon --out jwks`: `200` JSON each. The JWKS must hold only public key members (no `d`): `jq '[.keys[] | has("d")] | any' $E/jwks.json` is `false`. On an instance the client is in loopback mode and `keys` is usually empty, which makes that check vacuous; record the key count. `GET /oauth-import-client-metadata.json --anon --out import-client-metadata`: `200` JSON whose `scope` is `atproto` plus one read-only `space:` scope per importable app (`ImportLists` in `oauth/scopes/scopes.go`) and no `include:` or `repo:` scope.
- **Generated feed.** With a `web_sources` row arranged as in [generated-feeds](./generated-feeds.md), `GET /feed/<id> --anon --out web-feed-anon`: `200`, `<rss version="2.0">` with one `<item>` per stored post; `GET /web/<id> --anon` serves the same body. `GET /feed/unknown --anon` and `GET /web/unknown --anon`: `404`.
- **Dev login availability.** `GET /__dev/login --anon --out dev-login`: `{"enabled":true}` on a doctor-exit-0 run, `404` otherwise. `GET /dev/login --anon` matches no route: `404`, never the dev login.
- **Negative.** `GET /api/unknown --anon`: `404` with the `Error` page, like any unknown path. `GET /login` while anonymous is `200` with `component` `Auth/Login`.

## Evidence

- `about.json` + `.status`, `about.png`
- `web-feed-anon.json`
- `up.status`, `client-metadata.json`, `import-client-metadata.json`, `jwks.json`, `dev-login.json`

## Gotchas

- `verify:visit --out` names its output `.json` even for HTML bodies such as `/about`.
- `/__dev/*` is served only under `APP_ENV=local`; every instance runs local, so the production 404 is proven by `TestDevLoginIsServedOnlyWhenTheLocalEnvironmentOptsIn` in `tests/feature/dev_login_test.go` and `tests/feature/styleguide_test.go`, not a drive. The `__dev` prefix is a naming convention; `DevLoginEnabled` and the `APP_ENV` check in `routes/public.go` are the gates.
