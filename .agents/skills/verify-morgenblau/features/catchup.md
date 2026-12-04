# From the past week

Today's digest ends with `From the past week`, a link to `/catchup`: at most ten posts from the seven local days before today, newsletters included, best post per source, a source that publishes less often ranking higher. The reader records an open once a post stays open for ten seconds; an open from before today damps that post (SPEC.md, Digest and Reader; Reading metadata).

Help article: none

## Sub-features

- `catchup-page` `/catchup` (`resources/js/pages/Digest/Catchup.tsx`): `Back to digest`, heading `From the past week`, one row per post linking `/entry/<slug>?from=%2Fcatchup` with the source and weekday, or `A quiet week.` when nothing qualifies.
- `catchup-props` `GET /catchup` renders `Digest/Catchup` (`handlers/catchups`) with the deferred `catchup` `{entries}`; the ranking and its constants live in `actions/catchup.go`. Today's posts never appear. The week is in the zone the `X-Timezone` header names, UTC when it is missing or unknown.
- `opens` the reader posts `POST /entry/{slug}/open`, or `POST /newsletters/messages/{id}/open` for a newsletter, ten seconds after opening (`useEntryOpen` in `resources/js/hooks/use-entry-open.ts`); each writes one `entry_opens` row per reader and entry.

## How to reach it

- Browser: the `From the past week` link at the end of `/`, or `goto /catchup`.
- HTTP: the routes above (`routes/reading.go`, `routes/newsletters.go`).

## Drive and prove

Preconditions:

- Doctor exit `0`, `$V verify:login $S`, browser signed in. Add `$F/feeds/valid.xml`, `$F/feeds/atom.xml` and `$F/feeds/latin1.xml` with a `title` each (`POST /sources` as in [subscriptions](./subscriptions.md)), and `$V verify:wait $S`.

- **Empty.** `$V verify:visit $S GET /catchup --out catchup-empty`: `props.catchup.entries` is `[]`, since every fixture entry is today's or years old.
- **Past week.** Move two entries into the past week in the disposable database only, and note it in `$E/notes.md`: `$SQL -c "update feed_entries set published_at = now() - interval '2 days' where feed_id = (select id from feeds where feed_url = '$F/feeds/atom.xml'); update feed_entries set published_at = now() - interval '3 days' where feed_id = (select id from feeds where feed_url = '$F/feeds/latin1.xml')"`. `$V verify:visit $S GET /catchup --out catchup`: `Atom fixture entry published just now` then `Grüße aus Zürich, café crème`, and no `Fixture entry published just now` (today's).
- **Page.** On `/`, click link `From the past week`: `/catchup` shows heading `From the past week` and both posts linking `?from=%2Fcatchup` (`catchup.png`). `Back to digest` returns to `/`.
- **Opens.** Open the Atom post from `/catchup` and wait 12 seconds: `requests` shows `POST /entry/<slug>/open` `204`, and `$SQL -c "select e.slug, o.newsletter_message_id from entry_opens o left join feed_entries e on e.id = o.feed_entry_id"` holds `<slug>`. `GET /catchup` keeps the same order, since today's opens do not count. Move the open before today (`update entry_opens set opened_at = now() - interval '2 days'`): the Atom post now ranks below the latin1 post. A newsletter delivered as in [newsletters](./newsletters.md) and left open 12 seconds posts `/newsletters/messages/<id>/open` and adds a row with its `newsletter_message_id`.
- **Negative.** `$V verify:visit $S POST /entry/unknownslug/open`: `404`; with `--anon`: `401`. `GET /catchup --anon` redirects to `/login`. A repeated open answers `204` and keeps one row.

## Evidence

- `notes.md`, `catchup-empty.json`, `catchup.json`, `catchup.png`
- `inspect-before.json`, `inspect-after.json`

## Gotchas

- An add without a `title` shows no source name on `/catchup`; the weekday stands alone.
- `verify:visit` reads the week in UTC. Run the past-week moves far enough from midnight UTC that both the browser's zone and UTC count them in the same week.
