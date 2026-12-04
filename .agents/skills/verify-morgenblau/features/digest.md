# Daily digest

The signed-in home screen. It shows one day's entries from the reader's subscriptions and private newsletters, today by default, with a date strip in the app header for moving between days. Each item opens its entry in the [reader](./entry-reader.md).

Help article: none

## Sub-features

- `digest-today` `/` lists today's entries, or, when empty, `A quiet day.` (`None of your sources published anything on this day.`) for a reader with sources and `Good <morning|afternoon|evening>. Nothing to read yet.` with `Add your first source` for one without (`EmptyDigest` in `resources/js/pages/Digest/Index.tsx`), or keeps its skeleton (`aria-busy`) while a sync runs on an empty day.
- `digest-date` `/?date=YYYY-MM-DD` shows that day; a future or unparseable date shows today (`DigestDay` in `actions/entries.go`).
- `date-nav` the header's `Digest date` navigation (`DigestDateNav` in `resources/js/components/app-header.tsx`, only on `/`) links three days before the selected day and up to three after it, never past today (`digestDateRange` in `resources/js/lib/digest-dates.ts`); the selected one has `aria-current="date"`.
- `fold` a source with several entries on one day shows its latest in place and folds the rest beneath it behind `Show <n> more from <source>` (`+<n> more`, `aria-expanded`); the open group stays open when the reader comes back from a folded post (SPEC.md, Digest and Reader; `MoreFromSource` in `resources/js/pages/Digest/Index.tsx`).
- `day-keys` on `/`, `ArrowLeft`/`ArrowRight` (or `h`/`l`) move one day and `Shift+T` goes to today; past today an info toast answers instead. `Shift+D`/`Shift+S`/`Shift+L` switch modes and `,`/`Shift+I`/`Shift+E` open General, Import and Export anywhere signed in (`APP_MODES` and `SETTINGS_PAGES` in `resources/js/lib/paths.ts`); `shortcutKey` in `resources/js/lib/shortcuts.ts` leaves keys alone in text fields and dialogs.
- `post-keys` on `/` and the source pages, `ArrowDown`/`ArrowUp` (or `j`/`k`) select the next/previous post, hovering selects too, and `Enter` opens the selected one (`PostList` in `resources/js/components/ui/post-list.tsx`).
- `digest-props` `GET /?date=` renders `Digest/Index` (`handlers/digests`) with the deferred `digest` `{date, entries, hasActiveJob}` and `hasSources`, in the zone the `X-Timezone` header names (UTC when it is missing or unknown).
- `entry-props` `GET /entry/{slug}` renders `Entries/Show` (`handlers/entries`) with `slug` and the deferred `entry`, the reader's feed entry or newsletter message, or `null`.

## How to reach it

- Browser: `/`, `/?date=<day>`, the links in the header's `Digest date` (accessible names are full dates in the browser's en-US locale, such as `Tuesday, September 29, 2026`; `LC_ALL=en_US.UTF-8 date -d yesterday '+%A, %B %-d, %Y'` prints yesterday's with GNU date, `date -v-1d` with BSD date).
- HTTP: `GET /?date=<day>`, `GET /entry/{slug}`.

## Drive and prove

Preconditions:

- Doctor exit `0`, `$V verify:login $S`, browser signed in (see [sign-in](./sign-in.md)).
- The browser's zone: `eval "() => Intl.DateTimeFormat().resolvedOptions().timeZone"`. `verify:visit` reads UTC days; when the browser's zone puts today on another date than UTC, assert dates in the browser only.
- Digest content: a newsletter delivered today is the local, PDS-free way to get an entry. Read the address from any page's `props.auth.user.newsletterAddress` and deliver as in [newsletters](./newsletters.md) (`$V verify:mail $S --to <address>`, which waits for the processing).

- **Empty day.** Before any delivery, `$V verify:visit $S GET / --out digest-empty`: `component` `Digest/Index` and `props.digest.entries` empty, since the run's account starts with no subscriptions.
- **Entry appears.** After delivery, sign the browser in (`/login`, `Log me in`), `goto /`, `find "Morgenblau local newsletter sample"`: a link to `/entry/<entrySlug>?from=<today>` with the sender line `sample@sender.example`. `screenshot --filename=digest-today.png`.
- **Props agree.** `$V verify:visit $S GET / --out digest`: `props.digest.entries` holds an entry with `contentType` `newsletter`, `title` `Morgenblau local newsletter sample`, and an `entrySlug`.
- **Entry detail.** `$V verify:visit $S GET /entry/<entrySlug> --out entry`: `component` `Entries/Show` with the same title in `props.entry`.
- **Folding.** Deliver a second issue from the same sender, `$V verify:mail $S --to <address> --subject "Example folded issue"`, and reload `/`: link `Example folded issue` leads, the first issue is no link, and button `Show 1 more from sample@sender.example` follows. Click it: it reads `Hide 1 more from sample@sender.example` with `aria-expanded` `true` and link `Morgenblau local newsletter sample` appears beneath (`digest-fold-open.png`). Open that link and `go-back`: the group is still open.
- **Date navigation.** `click "getByRole('link', { name: '<yesterday full date>' })"`, then `eval "() => location.search"`: `?date=<yesterday>`; the newsletter item is gone; `screenshot --filename=digest-yesterday.png`. `goto "/?date=2999-01-01"`: the heading shows today's weekday and `eval "() => document.querySelector('[aria-current=date]')?.getAttribute('aria-label')"` is today. `$V verify:visit $S GET "/?date=2999-01-01" --out digest-future`: `200`, `props.digest.date` is today with today's entries.
- **Primary sources.** `$V verify:visit $S POST /sources --data '{"feedUrl":"'$F'/feeds/valid.xml","primary":true}'` (`F` as in [subscriptions](./subscriptions.md)) and `$V verify:wait $S`. On `/`, list `Primary sources` comes first and holds `Fixture entry published just now`; the newsletter follows in the ordinary list (`digest-primary.png`).
- **Collecting.** On a fresh account, add `$F/feeds/held.xml` through `Add your first source`, `curl -X POST $F/control/hold/on` once its preview shows, then click `Add to sources`: while `inspect` lists its `fetch_feed` sync run as `pending` or `running`, `main [aria-busy=true]` holds the skeleton and `eval "() => document.querySelector('main').innerText"` has no empty-state copy (read `innerText`, and expect the skeleton's sample headlines in it: the skeleton renders the sample digest, hidden only from screen readers); `curl -X POST $F/control/hold/off` and `Fixture entry that arrived after the hold` replaces it.
- **Keys.** On `/` with nothing focused (`eval "() => document.activeElement?.blur()"`), catch toasts with a MutationObserver on `[data-sonner-toast]`. `ArrowRight` stays on `/` and toasts `Today is the latest digest`; `ArrowLeft` and `h` step back to `?date=<yesterday>` and `?date=<the day before>`, `l` forward, and `Shift+T` returns to `/`, where it toasts `Already showing today`. `Shift+S`, `Shift+L`, `,`, `Shift+I`, `Shift+E` and `Shift+D` land on `/sources`, `/library`, `/settings/general`, `/settings/import`, `/settings/export` and `/`. Back on `/`, `ArrowDown` marks the first `[data-post]` row `data-selected`, `j`/`k` and `ArrowUp` move the mark, hovering a row moves it there, and `Enter` opens that row's entry. Typed into `Website or feed URL` in `Add a source`, `h` and `Shift+S` stay text and the page stays on `/`.
- **Negative.** `$V verify:visit $S GET "/?date=not-a-date"`: `props.digest.date` is today. `$V verify:visit $S GET /entry/unknownslug`: `props.entry` is `null`, which the page shows as `Post unavailable`. `GET / --anon` redirects to `/login`.

## Evidence

- `digest-empty.json`, `digest.json`, `digest-future.json`, `entry.json`
- `digest-today.png`, `digest-fold-open.png`, `digest-yesterday.png`, `digest-primary.png`
- `inspect-before.json`, `inspect-after.json`

## Gotchas

- The digest groups by the browser's local day, which the page sends as `X-Timezone`. `verify:visit` sends none and reads UTC days, so a late-evening delivery can land on different days in the two.
- Feeds the run adds bring their entries next to the newsletter. Assert on titles, not on counts. For a feed entry today without network, follow `$F/feeds/valid.xml` as in [subscriptions](./subscriptions.md): `Fixture entry published just now` lands on today.
- Undated items: `$F/feeds/undated.xml` carries a Hugo zero-date `Fixture about page`, which stays out of every digest and is listed undated on its source page. `curl -X POST $F/control/undated/later` adds `Fixture undated entry found later`, which the next refresh puts on today.
- Date-only items: `$F/feeds/dateonly.xml` dates `Fixture date-only entry from the first fetch` with today's UTC date and no time; as first-fetch history it takes noon UTC, or its fetch time before noon UTC. `curl -X POST $F/control/dateonly/later` adds `Fixture date-only entry found later`, which the next refresh (`POST /digest/refresh`, then `verify:wait`) dates with its fetch time, so it sorts above the entries already there (the first-fetch entry included when the run is before noon UTC), not at 00:00 UTC below them.
