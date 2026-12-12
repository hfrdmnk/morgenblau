# Private storage switch

A reader whose public sources and saves sit on a PDS with Spaces sees a lock banner above today's posts and a "Sources and saved articles" section in general settings. The switch moves their records into their `blue.morgen.personal` space in a queued job. `pds/move.go` owns the move; `components/private-storage-banner.tsx` and `components/private-storage-section.tsx` own the screens.

## Arrange a switchable reader

The run's PDS supports Spaces, so a new account goes private on its first record. To get public records first, after `$V verify:login $S`:

1. `$SQL -c "update users set storage='public'"`.
2. Add sources and saves: `POST /sources --data '{"feedUrl":"'$F'/feeds/valid.xml"}'`, `POST /saves --data '{"itemUrl":"https://blog.example.com/post"}'`, then `$V verify:wait $S`. The login sync finds public records and sets `users.storage` to `switchable`.

## Banner

- In the browser, sign in and open `/`: an aside named "Private sources" with "Let’s do it" and "Not now".
- `Not now` hides it, stores `morgenblau:private-storage-banner-dismissed` in `localStorage`, and toasts "You can make them private later in General settings."
- `Let’s do it` opens `/settings/general?make-private` with the confirm dialog open.

## Dialog and switch

- Three cards; a fourth, with the eye, only when a `standardfeed` subscription row exists. Counts come from the mirror.
- `Make them private` sets `storage` to `moving` and creates a `move_to_private` row in `sync_runs`; the section shows "Making them private", "N of M" and a blue bar while it polls.
- After `$V verify:wait $S`: the run is `done`, `storage` is `private`, every `at_uri` starts with `at:space/`, and `com.atproto.repo.listRecords` on the run's PDS (`pds.url` in `run/state.json`) lists nothing in either collection. The section shows the finished state with the pds.ls link, and the banner is gone.

## Negative proofs

- A reader with `storage` `public` (no Spaces) or `private` gets no banner and no offer; `POST /settings/private-storage` answers `not_found`.
