# Cutover from Fly to Laravel Cloud

A one-time move of production from `app/` (Fly, SQLite on the `morgenblau_data` volume) to this app (Laravel Cloud, Postgres). `laravel cutover:import` in [`commands/cutover_import.go`](../commands/cutover_import.go) does the data; this page covers the rest. Questions for the operator are marked **Q**.

## What moves

The command prints the full list with read, written and skipped counts and a reason for each skip. In short:

- **Imported:** one `users` row per DID the old app knew, with `user_settings.public_following` as `users.public_following`; all newsletter data (addresses, so publishers keep sending to the same local parts, plus sources, messages, inline assets, saves and pending receipts); generated feeds (`web_sources` with their IDs, aliases, items, polls, repairs, model spend), because PDS records and outside readers fetch `/feed/<id>` and `/web/<id>`; the feed cache (`feeds`, `feed_entries` with their slugs and IDs); the subscription and save mirrors with their rkeys; `entry_opens`.
- **Dropped:** `oauth_sessions` and `oauth_auth_requests` (readers sign in again), `video_transcripts` (cache), `goose_db_version`, Litestream's `_litestream_*` tables.
- An archive with a table the command does not know is refused, as is a timestamp in a format `app/` never wrote. Either way, nothing is written.

## 1. Freeze and copy the database off Fly

Run these from `app/`, where `fly.toml` names the app (`morgenblau`). Litestream restores a single, checkpointed file. The importer refuses a database whose `-wal` file still holds writes, and a bare `sftp get` of `/data/morgenblau.db` would quietly leave that WAL behind.

```sh
fly ssh console --app morgenblau -C '/app/litestream sync -socket /data/litestream.sock -wait /data/morgenblau.db'
fly ssh console --app morgenblau -C '/app/litestream restore -integrity-check full -o /tmp/cutover.db /data/morgenblau.db'
fly ssh sftp get /tmp/cutover.db ./cutover.db --app morgenblau
fly ssh console --app morgenblau -C 'rm /tmp/cutover.db'
```

The file holds private newsletter content. Keep it on an encrypted disk and delete it after step 5.

Anything Fly writes after the copy is lost: newsletters that arrive, opens, setting changes. PDS records are unaffected, because sync rebuilds them.

- **Q:** How do we freeze writes for the copy window? Options are to stop the Machine after the restore (`fly machine stop`) or to accept a few minutes of drift.
- **Q:** Does PostShiba retry a webhook that fails or times out, and for how long? If it does, newsletters can be held during the switch instead of lost.

## 2. Prepare Laravel Cloud

Create the environment, attach a Serverless Postgres database (Cloud injects `DATABASE_URL`) and add `./app migrate --force` to the deploy commands, as `go.laravel.com` `deployment.md` describes. Deploy once so the schema exists. Do not point DNS at Cloud yet: the importer refuses a database that already holds users, and any visit that signs in creates one.

### Environment variables

| Variable                                                                                                                | What to do                                                                                                                                               |
| ----------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `APP_KEY`                                                                                                               | New. Cloud generates it per environment. It encrypts Laravel's sessions and the `crypt.Encrypted` OAuth session rows.                                    |
| `APP_ENV=production`, `APP_DEBUG=false`, `APP_URL`                                                                      | New. `APP_URL=https://app.morgen.blue`.                                                                                                                  |
| `DATABASE_URL`                                                                                                          | Injected by Cloud.                                                                                                                                       |
| `QUEUE_CONNECTION=cloud`, `CACHE_STORE=database`                                                                        | New, per `deployment.md`.                                                                                                                                |
| `BLUESKY_OAUTH_PRIVATE_KEY`                                                                                             | Copy it from Fly. Keeping the key keeps `/oauth-jwks.json` the same, so authorization servers that cached it keep working.                               |
| `BLUESKY_CLIENT_ID`, `BLUESKY_REDIRECT`, `BLUESKY_OAUTH_CLIENT_URI`, `BLUESKY_OAUTH_CLIENT_NAME`, `BLUESKY_OAUTH_SCOPE` | Copy the values from `app/fly.toml`. The client ID is the URL of `/oauth-client-metadata.json` on the app's domain, so it changes if the domain changes. |
| `ALPHA_ENABLED`, `ALPHA_ALLOWED_DIDS`, `ADMIN_DIDS`                                                                     | Copy them.                                                                                                                                               |
| `NEWSLETTER_DOMAIN`, `POSTSHIBA_WEBHOOK_SECRET`                                                                         | Copy them.                                                                                                                                               |
| `ANTHROPIC_API_KEY`, `WEB_MODEL_DAILY_USD`                                                                              | Copy them if they are set on Fly.                                                                                                                        |
| `FEEDBACK_EMAIL` and mail settings                                                                                      | Copy `FEEDBACK_EMAIL`. App/'s `MAIL_FROM` and `MAIL_SMTP_*` become Laravel's `MAIL_*` variables.                                                         |
| `CLOUDFLARE_ORIGIN_SECRET`                                                                                              | Copy it if Cloudflare keeps proxying in front of Cloud (see Q below).                                                                                    |
| `SESSION_COOKIE_KEY`, `SESSION_STORE_KEYS`, `DB_PATH`, `LITESTREAM_*`, `SMTP_*`, `PORT`                                 | Drop them.                                                                                                                                               |

Keep the domain `app.morgen.blue`. Readers' PDS subscription records name `https://app.morgen.blue/feed/<id>` and `/web/<id>`, and the generated-feed base URL comes from `BLUESKY_CLIENT_ID`'s host. A new domain would break every generated-feed subscription and change the OAuth client ID.

- **Q:** Does the domain stay `app.morgen.blue`? This runbook assumes it does.
- **Q:** Does Cloudflare stay as a proxy in front of Laravel Cloud? If not, unset `CLOUDFLARE_ORIGIN_SECRET`; if so, check that Cloud accepts a proxied custom domain.
- **Q:** Which Laravel `MAIL_*` settings carry the PostShiba SMTP relay that `app/` used?

## 3. Import

Run the import from a trusted machine with this repository, against the Cloud database's credentials (**Organization → Resources → Databases → View credentials**). Host environment variables override `.env`:

```sh
cd app-laravel
export DATABASE_URL='postgres://USER:PASSWORD@HOST/DB?sslmode=require'
go run . cutover:import --from ../app/cutover.db --dry-run
go run . cutover:import --from ../app/cutover.db
```

`--dry-run` imports inside a transaction, prints the report, then rolls back. The real run is one transaction: either everything lands or nothing does. A second run refuses, because users now exist; `--allow-existing-users` is only for importing beside readers who are not in the archive. Check the report: subscriptions, saves, newsletter messages and web sources should all show 0 skipped. Feed opens may skip an open whose entry was already swept.

`cloud command:run` does not suit this job: the archive would have to sit on the instance's ephemeral filesystem.

- **Q:** Can Cloud's database credentials reach this machine directly, or do they need an IP allowlist?

## 4. Switch DNS

In Cloudflare, point `app.morgen.blue` at Laravel Cloud's domain target, following Cloud's custom-domain instructions. The PostShiba webhook keeps its URL (`https://app.morgen.blue/webhooks/postshiba`), so the switch moves it too. Check that these respond:

```sh
curl -fsS https://app.morgen.blue/up
curl -fsS https://app.morgen.blue/oauth-client-metadata.json
curl -fsS https://app.morgen.blue/oauth-jwks.json
curl -fsS https://app.morgen.blue/feed/<a web source id>
```

## What readers see

Readers sign in once. Their old session cookie means nothing to the new app, so they land on the sign-in page. After sign-in, sync reconciles their subscriptions and saves from the PDS. Their newsletter address, newsletters, Library, tags, read state, public following setting and generated feeds are already in place.

## Rollback

Keep the Fly Machine and its volume until Cloud has run cleanly for a while. Stop the Machine, but do not destroy it. To roll back, start the Machine again and point the `app.morgen.blue` A/AAAA records in Cloudflare back at Fly's IPs (`fly ips list --app morgenblau`), proxied, with SSL mode Full (strict), as `app/DEPLOY.md` describes. Readers sign in once more, because their Cloud sessions are not valid on Fly. Anything written on Cloud in between is lost on Fly: newsletters that arrived, opens and setting changes. PDS records reconcile.

- **Q:** How long does Fly stay up as the rollback target before `app/` and the volume are deleted?
