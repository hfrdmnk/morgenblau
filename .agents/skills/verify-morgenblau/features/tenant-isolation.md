# Reader isolation

Every reader's data is scoped by `user_id`. Another reader's newsletter sources, messages and saves are invisible: the routes answer 404 for them on every verb, never 403, and anonymous callers are sent to `/login` or get 401. PDS-backed subscriptions and saves are scoped the same way in SQL.

Help article: none

## Sub-features

- `foreign-newsletter-404` the run's account gets 404 for a second reader's source (read, edit, stop, resume, unsubscribe, delete), message image consent, move, open, save, save tags, unsave, extract and inline asset, and the reader shows `Post unavailable` for its message.
- `foreign-not-listed` the second reader's source is absent from the run account's `GET /sources/newsletters` and digest.
- `anon` the same page routes redirect to `/login` without a session, and the asset route answers 401.

## How to reach it

- HTTP: the `/sources/newsletters/*`, `/newsletters/messages/*`, `/newsletter-saves*` and `/api/newsletter-assets/*` routes in `routes/newsletters.go`, and `/entry/*` in `routes/reading.go`.
- Browser: `/entry/<slug>` of the second reader's message.

## Drive and prove

Preconditions:

- Instance up. `$V verify:foreign $S > $E/foreign.json` creates a second reader (placeholder DID) with a newsletter address; `$V verify:mail $S --to "$(jq -r .address $E/foreign.json)"` delivers to it through the real webhook path and waits for the processing.
- `$V verify:inspect $S --out inspect-foreign`: the second reader's `newsletter_sources` id and `newsletter_messages` id and `entry_slug`. Its inline asset token: `$SQL -c "select token from newsletter_inline_assets where message_id='<messageId>'"`.
- For the unsave probe, arrange a save owned by the second reader: `$SQL -c "insert into newsletter_saves (id, user_id, message_id, created_at) values ('01EXAMPLEFOREIGNSAVE000000', (select id from users where did='<foreign did>'), '<messageId>', now())"`.

- **Anonymous.** `GET /sources/newsletters/<sourceId> --anon --out anon-foreign-source` redirects to `/login`, and `GET /api/newsletter-assets/<token> --anon --out anon-foreign-asset` answers `401`. `$V verify:browser $S -- open /entry/<entrySlug>`: ends on `/login`; `screenshot --filename=entry-anon.png`.
- **Signed in (doctor exit 0).** After `$V verify:login $S` and `GET /`, each of these answers `404` (the `Error` page):
  - `GET /sources/newsletters/<sourceId> --out foreign-source`
  - `POST /newsletters/messages/<messageId>/images`
  - `POST /newsletters/messages/<messageId>/move --data '{"newSourceTitle":"Example"}'`
  - `POST /newsletter-saves --data '{"messageId":"<messageId>"}'`
  - `PATCH /sources/newsletters/<sourceId> --data '{"title":"Example"}'`, `POST /sources/newsletters/<sourceId>/stop`, `DELETE /sources/newsletters/<sourceId>/stop`
  - `POST /entry/<entrySlug>/extract`
  - `GET /api/newsletter-assets/<token>`
  - `DELETE /newsletter-saves/01EXAMPLEFOREIGNSAVE000000`, `PATCH /newsletter-saves/01EXAMPLEFOREIGNSAVE000000 --data '{"tags":["x"]}'`
  - `DELETE /sources/newsletters/<sourceId>`, `POST /sources/newsletters/<sourceId>/unsubscribe`, `POST /newsletters/messages/<messageId>/open`
  And `GET /entry/<entrySlug> --out foreign-entry` renders `Entries/Show` with `props.entry` `null` (`Post unavailable`). Collect the statuses in `probes.txt`.
- **Not listed.** `GET /sources/newsletters` and `GET /` do not mention the second reader's source or message.
- **Unchanged.** `$V verify:inspect $S --out inspect-after`: the second reader's message still has `remote_images_allowed` false and the same `source_id`, its source keeps its title and `active` status. `inspect` only counts newsletter saves, so `$SQL -c "select * from newsletter_saves" > $E/saves-after.txt`: the arranged save is the only row.

## Evidence

- `foreign.json`, `mail.log`, `inspect-foreign.json`, `inspect-after.json`
- `anon-foreign-source.json` + `.status`, `anon-foreign-asset.status`, one `.status` per signed-in probe, `foreign-entry.json`, `probes.txt`
- `entry-anon.png`

## Gotchas

- Dev login signs in only the run's account, so the second reader exists only in the run database. It cannot sign in; isolation is proven from the run account's side.
- `verify:foreign` and the arranged save are the only direct database writes; they set up the second reader. Everything after them goes through the webhook and the routes.
- The signed-in form posts return to the last page visited, so a probe that wrongly succeeded would land there with no `Error` page: read the status, not only the body.
