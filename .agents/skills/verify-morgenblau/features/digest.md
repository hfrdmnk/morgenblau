# Daily digest

The signed-in home screen. It shows one day's entries from the reader's subscriptions and private newsletters, today by default, with a date strip in the app header for moving between days. Each item opens its entry in the [reader](./entry-reader.md).

Help article: none

## Sub-features

- `digest-today` `/` lists today's entries, or, when empty, `A quiet day.` (`None of your sources published anything on this day.`) for a reader with sources and `Good <morning|afternoon|evening>. Nothing to read yet.` with `Add your first source` for one without (`EmptyDigest` in `frontend/src/pages/digest.tsx`), or keeps its skeleton (`aria-busy`) while a sync runs on an empty day.
- `digest-date` `/?date=YYYY-MM-DD` shows that day; the UI shows today for a future date.
- `date-nav` the header's `Digest date` navigation (`DigestDateNav` in `frontend/src/components/app-header.tsx`, only on `/`) links three days before the selected day and up to three after it, never past today (`digestDateRange` in `frontend/src/lib/digest-dates.ts`); the selected one has `aria-current="date"`.
- `fold` a source with several entries on one day shows its latest in place and folds the rest beneath it behind `Show <n> more from <source>` (`+<n> more`, `aria-expanded`); the open group stays open when the reader comes back from a folded post (SPEC.md, Digest and Reader; `MoreFromSource` in `frontend/src/pages/digest.tsx`).
- `day-keys` on `/`, `ArrowLeft`/`ArrowRight` (or `h`/`l`) move one day and `Shift+T` goes to today; past today an info toast answers instead. `Shift+D`/`Shift+S`/`Shift+L` switch modes and `,`/`Shift+I`/`Shift+E` open General, Import and Export anywhere signed in (`APP_MODES` and `SETTINGS_PAGES` in `frontend/src/lib/paths.ts`); `shortcutKey` in `frontend/src/lib/shortcuts.ts` leaves keys alone in text fields and dialogs.
- `post-keys` on `/` and the source pages, `ArrowDown`/`ArrowUp` (or `j`/`k`) select the next/previous post, hovering selects too, and `Enter` opens the selected one (`PostList` in `frontend/src/components/ui/post-list.tsx`).
- `digest-api` `GET /api/digest?date=&timezone=` returns `{date, entries, hasActiveJob}`. It does not clamp a future date (it answers that day, empty); a bad `date` or unknown `timezone` is `400`.
- `entry-api` `GET /api/entries/{slug}` returns one entry (feed entry or newsletter message) for the reader.

## How to reach it

- Browser: `/`, `/?date=<day>`, the links in the header's `Digest date` (accessible names are full dates in the browser's en-US locale, such as `Tuesday, September 29, 2026`; `LC_ALL=en_US.UTF-8 date -d yesterday '+%A, %B %-d, %Y'` prints yesterday's with GNU date, `date -v-1d` with BSD date).
- API: `GET /api/digest`, `GET /api/entries/{slug}`.

## Drive and prove

Preconditions:

- Doctor exit `0`, `$V login $S`, browser signed in (see [sign-in](./sign-in.md)).
- The browser's zone: `eval "() => Intl.DateTimeFormat().resolvedOptions().timeZone"`. The API calls below show `Europe/Zurich`; pass that zone instead.
- Digest content: a newsletter delivered today is the local, PDS-free way to get an entry. Create the address and deliver as in [newsletters](./newsletters.md) (`POST /api/newsletters/address`, `$V mail`), wait about 5 seconds for the processor.

- **Empty day.** Before any delivery, `$V api $S GET "/api/digest?timezone=Europe/Zurich" --out digest-empty`: `entries` is empty, since the run's account starts with no subscriptions.
- **Entry appears.** After delivery, sign the browser in (`/login`, `Log me in`), `goto /`, `find "Morgenblau local newsletter sample"`: a link to `/entry/<entrySlug>?from=<today>` with the sender line `sample@sender.example`. `screenshot --filename=digest-today.png`.
- **API agrees.** `$V api $S GET "/api/digest?timezone=Europe/Zurich" --out digest` holds an entry with `contentType` `newsletter`, `title` `Morgenblau local newsletter sample`, and an `entrySlug`.
- **Entry detail.** `$V api $S GET /api/entries/<entrySlug> --out entry`: `200` with the same title.
- **Folding.** Deliver a second issue from the same sender, `$V mail $S -to <address> -subject "Example folded issue"`, and reload `/`: link `Example folded issue` leads, the first issue is no link, and button `Show 1 more from sample@sender.example` follows. Click it: it reads `Hide 1 more from sample@sender.example` with `aria-expanded` `true` and link `Morgenblau local newsletter sample` appears beneath (`digest-fold-open.png`). Open that link and `go-back`: the group is still open.
- **Date navigation.** `click "getByRole('link', { name: '<yesterday full date>' })"`, then `eval "() => location.search"`: `?date=<yesterday>`; the newsletter item is gone; `screenshot --filename=digest-yesterday.png`. `goto "/?date=2999-01-01"`: the heading shows today's weekday and `eval "() => document.querySelector('[aria-current=date]')?.getAttribute('aria-label')"` is today. `$V api $S GET "/api/digest?date=2999-01-01&timezone=Europe/Zurich" --out digest-future`: `200`, `date` `2999-01-01`, no entries.
- **Primary sources.** `POST /api/subscriptions --data '{"feedUrl":"'$F'/feeds/valid.xml","primary":true}'` (`F` as in [subscriptions](./subscriptions.md)) and wait until `GET /api/jobs/active` is `null`. On `/`, list `Primary sources` comes first and holds `Fixture entry published just now`; the newsletter follows in the ordinary list (`digest-primary.png`).
- **Collecting.** On a fresh account, add `$F/feeds/held.xml` through `Add your first source`, `curl -X POST $F/control/hold/on` once its preview shows, then click `Add to sources`: while `/api/jobs/active` is `running`, `main [aria-busy=true]` holds the skeleton and `eval "() => document.querySelector('main').innerText"` has no empty-state copy (read `innerText`, and expect the skeleton's sample headlines in it: the skeleton renders the sample digest, hidden only from screen readers); `curl -X POST $F/control/hold/off` and `Fixture entry that arrived after the hold` replaces it.
- **Keys.** On `/` with nothing focused (`eval "() => document.activeElement?.blur()"`), catch toasts with a MutationObserver on `[data-sonner-toast]`. `ArrowRight` stays on `/` and toasts `Today is the latest digest`; `ArrowLeft` and `h` step back to `?date=<yesterday>` and `?date=<the day before>`, `l` forward, and `Shift+T` returns to `/`, where it toasts `Already showing today`. `Shift+S`, `Shift+L`, `,`, `Shift+I`, `Shift+E` and `Shift+D` land on `/sources`, `/library`, `/settings/general`, `/settings/import`, `/settings/export` and `/`. Back on `/`, `ArrowDown` marks the first `[data-post]` row `data-selected`, `j`/`k` and `ArrowUp` move the mark, hovering a row moves it there, and `Enter` opens that row's entry. Typed into `Website or feed URL` in `Add a source`, `h` and `Shift+S` stay text and the page stays on `/`.
- **Negative.** `$V api $S GET "/api/digest?date=not-a-date"`: `400`. `GET "/api/digest?timezone=Mars/Olympus"`: `400` `invalid timezone`. `$V api $S GET /api/entries/unknownslug`: `404`.

## Evidence

- `digest-empty.json`, `digest.json`, `digest-future.json`, `entry.json`
- `digest-today.png`, `digest-fold-open.png`, `digest-yesterday.png`, `digest-primary.png`
- `inspect-before.json`, `inspect-after.json`

## Gotchas

- The digest groups by the browser's local day. Pass `timezone` explicitly on API calls and use the same zone as the browser, or a late-evening delivery lands on another day.
- Feeds the run adds bring their entries next to the newsletter. Assert on titles, not on counts. For a feed entry today without network, follow `$F/feeds/valid.xml` as in [subscriptions](./subscriptions.md): `Fixture entry published just now` lands on today.
- Undated items: `$F/feeds/undated.xml` carries a Hugo zero-date `Fixture about page`, which stays out of every digest and is listed undated on its source page. `curl -X POST $F/control/undated/later` adds `Fixture undated entry found later`, which the next refresh puts on today.
- Date-only items: `$F/feeds/dateonly.xml` dates `Fixture date-only entry from the first fetch` with today's UTC date and no time; as first-fetch history it takes noon UTC, or its fetch time before noon UTC. `curl -X POST $F/control/dateonly/later` adds `Fixture date-only entry found later`, which the next refresh (`POST /api/digest/refresh`) dates with its fetch time, so it sorts above the entries already there (the first-fetch entry included when the run is before noon UTC), not at 00:00 UTC below them.
