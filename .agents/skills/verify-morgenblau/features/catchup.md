# From the past week

Today's digest ends with `From the past week`, a link to `/catchup`: at most ten posts from the seven local days before today, newsletters included, best post per source, a source that publishes less often ranking higher. The reader records an open once a post stays open for ten seconds; an open from before today damps that post (SPEC.md, Digest and Reader; Reading metadata).

Help article: none

## Sub-features

- `catchup-page` `/catchup` (`frontend/src/pages/catchup.tsx`): `Back to digest`, heading `From the past week`, one row per post linking `/entry/<slug>?from=%2Fcatchup` with the source and weekday, or `A quiet week.` when nothing qualifies.
- `catchup-api` `GET /api/catchup?timezone=` returns `{entries}`; the ranking and its constants live in `internal/api/catchup.go`. Today's posts never appear; a bad `timezone` is `400`.
- `opens` the reader posts `POST /api/entries/{slug}/open`, or `POST /api/newsletters/messages/{id}/open` for a newsletter, ten seconds after opening (`useEntryOpen` in `frontend/src/hooks/use-entry-open.ts`); each writes one `entry_opens` row per reader and entry.

## How to reach it

- Browser: the `From the past week` link at the end of `/`, or `goto /catchup`.
- API: the routes above (`internal/server/routes.go`).

## Drive and prove

Preconditions:

- Doctor exit `0`, `$V login $S`, browser signed in. Add `$F/feeds/valid.xml`, `$F/feeds/atom.xml` and `$F/feeds/latin1.xml` with a `title` each (`F` as in [subscriptions](./subscriptions.md)), and wait until `GET /api/jobs/active` is `null`.

- **Empty.** `$V api $S GET "/api/catchup?timezone=UTC" --out catchup-empty`: `{"entries":[]}`, since every fixture entry is today's or years old.
- **Past week.** Move two entries into the past week in the disposable DB only, and note it in `$E/notes.md`: `sqlite3 $E/run/morgenblau.db "update feed_entries set published_at='<2 days ago>T10:00:00Z' where feed_url='$F/feeds/atom.xml'; update feed_entries set published_at='<3 days ago>T10:00:00Z' where feed_url='$F/feeds/latin1.xml'"`. `GET "/api/catchup?timezone=UTC" --out catchup`: `Atom fixture entry published just now` then `Grüße aus Zürich, café crème`, and no `Fixture entry published just now` (today's).
- **Page.** On `/`, click link `From the past week`: `/catchup` shows heading `From the past week` and both posts linking `?from=%2Fcatchup` (`catchup.png`). `Back to digest` returns to `/`.
- **Opens.** Open the Atom post from `/catchup` and wait 12 seconds: `requests` shows `POST /api/entries/<slug>/open` `204`, and `sqlite3 -readonly $E/run/morgenblau.db "select kind, entry_slug from entry_opens"` holds `feed|<slug>`. `GET /api/catchup` keeps the same order, since today's opens do not count. Move the open before today (`update entry_opens set opened_at='<2 days ago>T12:00:00Z'`): the Atom post now ranks below the latin1 post. A newsletter delivered as in [newsletters](./newsletters.md) and left open 12 seconds posts `/api/newsletters/messages/<id>/open` and adds a `newsletter` row.
- **Negative.** `GET "/api/catchup?timezone=Mars/Olympus"`: `400`. `GET /api/catchup --anon`: `401`. `POST /api/entries/unknownslug/open`: `404`; `--anon`: `401`. A repeated open answers `204` and keeps one row.

## Evidence

- `notes.md`, `catchup-empty.json`, `catchup.json`, `catchup.png`
- `inspect-before.json`, `inspect-after.json`

## Gotchas

- An API add without a `title` shows no source name on `/catchup`; the weekday stands alone.
