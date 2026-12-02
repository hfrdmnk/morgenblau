# Entry reader

Clicking a digest item opens `/entry/<slug>?from=<day>`, an in-app reader for feed entries and private newsletters. Blog posts can load the full article from the original page. Newsletters render inline images through a private asset route and keep remote images blocked until the reader allows them for that message.

Help article: none

## Sub-features

- `reader` `/entry/<slug>` (`frontend/src/pages/entry.tsx`) shows the title, source line and body. The reader rail (`frontend/src/components/reader-rail.tsx`) holds the save bookmark, the original link (labelled `Read original` and others, see `sourceActionLabel`) and the reading progress; below `sm` it is a bottom bar.
- `save` the bookmark saves at once and shows a `Saved to Library` toast whose `Add tags` (or `T`) opens a tag field; every article ends on the Morgenblau mark (`End of post`); a saved one continues the line with `Saved to your Library today` (`yesterday`, `3 days ago`, `on <date>`, from `savedState.savedAt`) and two icon buttons, `Add tags` (`Edit tags` once tagged), which opens the same field below the line, and `Remove from Library`. The text stands on the mark's horizon (`MarkLine` in `frontend/src/components/ui/mark-line.tsx`). Tag routes are in [saves](./saves.md).
- `back` the `Reader` navigation's `Back to digest` returns to `/?date=<from>`; `Escape` follows the same link.
- `step` `ArrowRight`/`ArrowLeft` (or `j`/`k`) open the next/previous entry of the list in `from` (a digest day or a source page), keeping `from`; at either end an info toast says there is none (`useEntrySteps` in `frontend/src/hooks/use-entry-steps.ts`).
- `extract` a blog post with a web URL ends with `Only seeing part of the article? Load the full article`; it calls `POST /api/entries/{slug}/extract`, which fetches the page, stores `feed_entries.extracted_body` and returns the entry. The page also extracts on load when the entry has no body.
- `inline-assets` newsletter inline (CID) images load from `GET /api/newsletter-assets/{token}`.
- `remote-images` a newsletter with remote images shows `Remote images are blocked` and `Load images`, which calls `POST /api/newsletters/messages/{id}/images`.
- `images` a feed entry's lead image loads from `GET /api/entries/{slug}/image`, and body images from `GET /api/entries/{slug}/images?src=<raw src>`, which answers only for an `<img>` the stored body or extracted article holds (`internal/api/entry_image.go`).
- `transcript` a YouTube video shows its transcript under the player (`frontend/src/components/reader-youtube.tsx`): `POST /api/entries/{slug}/transcript` fetches the caption track on the first open, stores it in `video_transcripts`, and answers `{status: "ready"|"none"}` or `502` when YouTube refuses. Timestamps are `Play from <time>` buttons once the embed answers its postMessage handshake.
- `unavailable` an unknown slug shows `Post unavailable`.

## How to reach it

- Browser: a digest item link on `/`, or `goto /entry/<entrySlug>` with a slug from `GET /api/digest`.
- API: `GET /api/entries/{slug}`, `POST /api/entries/{slug}/extract`, `POST /api/entries/{slug}/transcript`, `GET /api/newsletter-assets/{token}`, `POST /api/newsletters/messages/{id}/images`.

## Drive and prove

Preconditions:

- Doctor exit `0`, `$V login $S`, a newsletter delivered today as in [digest](./digest.md), browser signed in. A blog post entry for `extract` comes from the fixture feed the run adds first, `$F/feeds/valid.xml` as in [subscriptions](./subscriptions.md): `Fixture entry published just now` (`GET /api/digest`, `contentType` `blogpost`) links to a fixture page `$F/posts/fresh` titled `Example fixture article`.

- **Newsletter.** On `/`, `click "getByRole('link', { name: 'Morgenblau local newsletter sample' })"`: lands on `/entry/<entrySlug>?from=<today>`; `snapshot` shows the heading, `Remote images are blocked` and button `Load images`. `eval "() => [...document.querySelectorAll('article img')].map(i => [i.getAttribute('src'), i.naturalWidth])"`: the inline image is `/api/newsletter-assets/<token>` with a width above 0. `screenshot --filename=reader-newsletter-blocked.png`.
- **Load images.** Click `Load images`: the notice is gone, the remote `img` now has its `src`, and `inspect` shows `remote_images_allowed` 1. `screenshot --filename=reader-newsletter-images.png`.
- **Asset route.** `curl -b $E/run/cookies.txt <base_url>/api/newsletter-assets/<token>`: `200 image/png`; without the cookie `401`; an unknown token `404`. Keep the lines in `asset.txt`.
- **Back.** Click `Back to digest`: ends on `/?date=<today>`.
- **Full article.** Open the blog post's entry, note `sqlite3 -readonly $E/run/morgenblau.db "select length(coalesce(extracted_body,'')) from feed_entries where entry_slug='<slug>'"`, click `Load the full article`: the sentence is gone, the body grows and the stored length is above 0. `screenshot --filename=reader-article.png`. `$V api $S POST /api/entries/<slug>/extract --out extract`: `200` with the extracted `body`.
- **Save.** On the blog post's entry, complementary `Reader actions` holds button `Save to Library`, link `Read original`, button `Copy link` and progressbar `Reading progress`. Clicking `Copy link` writes the entry's original URL to the clipboard (wrap `navigator.clipboard.writeText` with `eval` to record it, since headless Chrome refuses `readText`) and the button turns into `Link copied`. Click `Save to Library` (catch the toast with a MutationObserver on `[data-sonner-toast]` set before the click): toast `Saved to Library` with `Add tags` (`reader-saved-toast.png`); `T` opens combobox `Add a tag`, and a typed tag plus Enter saves it (`GET /api/saves` shows it). The button reads `Remove from Library`, and the article ends with the mark, `Saved to your Library today`, and buttons `Add tags` and `Remove from Library` (`reader-filing.png`); `Remove from Library` unsaves it and only the mark is left. The rail's tooltips name their keys: `S` saves or removes, `O` opens the original, `C` copies the link, each with the same effect as its button. At 390 wide the rail is a bottom bar (`reader-mobile-bar.png`).
- **Image routes.** `POST /api/subscriptions --data '{"feedUrl":"'$F'/feeds/images.xml","primary":true}'` and wait for jobs: `Fixture entry with images` in `GET /api/digest` has `image` `/api/entries/<slug>/image`, which answers `200 image/jpeg` (the fixture's 16×12 PNG re-encoded). On `/`, its `Primary sources` item shows that image with a `naturalWidth` above 0 (`digest-image.png`); only primary items show images. In its reader, the body `img` points at `/api/entries/<slug>/images?src=<encoded $F/images/body.png>` and loads (`reader-body-image.png`); that URL answers `200 image/png`. Refusals: `/image` for an entry without one, a newsletter entry or an unknown slug, and `/images?src=` for a `src` the body does not hold (`$F/images/lead.png`), answer `404`; `--anon` answers `401` (`image-proxy-negatives.txt`).
- **Transcript.** `POST /api/subscriptions --data '{"feedUrl":"'$F'/feeds/video.xml","primary":true}'` and wait for jobs. `curl $F/control/youtube` counts the fixture's player and timedtext calls, so a cached open or a cooldown can be shown to reach nothing. `Fixture video with captions` (`exampleCap1`): `POST /api/entries/<slug>/transcript` answers `ready` with three cues, the row reads `exampleCap1|ready` (`sqlite3 -readonly $E/run/morgenblau.db "select video_id, status from video_transcripts"`), and a second call leaves the counter unchanged. In its reader, `Transcript` holds two paragraphs led by `0:00` and `1:05`, which become `Play from` buttons once the embed answers (`reader-transcript.png`). `Fixture video with auto-generated captions` (`exampleAuto`): `ready` with kind `asr`, and the heading reads `Transcript` `Auto-generated`. `Fixture video without captions` (`exampleNone`): `none`, a stored row, and no `Transcript` heading. `Fixture video hosted elsewhere`: the reader shows a `<video>` element and requests no transcript. `Fixture video YouTube refuses` (`exampleBusy`): `502`, no stored row, and its reader shows the plain embed with no error.
- **Step.** On the last post of today's list (`/entry/<slug>?from=<today>`, nothing focused), `ArrowLeft` and `k` open the post above it in the digest and `ArrowRight` and `j` come back, keeping `from`; `ArrowRight` on the last one stays put and toasts `No next post in this digest`.
- **Negative.** `goto /entry/unknownslug`: `Post unavailable`. `POST /api/entries/unknownslug/extract` and `POST /api/entries/<newsletter entrySlug>/extract`: `404` (newsletters are never extracted). `POST /api/entries/<slug>/extract --anon`: `401`.

## Evidence

- `reader-transcript.png`, `tr-<slug>.json` per video
- `reader-newsletter-blocked.png`, `reader-newsletter-images.png`, `reader-article.png`, `reader-unknown.png`, `reader-saved-toast.png`, `reader-filing.png`, `reader-mobile-bar.png`, `reader-copy-link.png`, `digest-image.png`, `reader-body-image.png`, `image-proxy-negatives.txt`
- `asset.txt`, `extract.json`, `extract-db.txt` (before and after lengths)
- `inspect-before.json`, `inspect-after.json`

## Gotchas

- Extraction fetches the entry's original page through the SSRF-guarded client, which reaches the run's fixture origin and the public internet only. An unreachable site answers `502` and the page says `The full article could not be loaded`: `blocked` for a public page, a failure for a fixture page.
- An extracted body is cached in the run DB, so a second `extract` returns it without fetching.
- The fixture server stands in for YouTube (`FEED_FIXTURE_ORIGIN` replaces `https://www.youtube.com` in `youtubeOrigin`), but the embed is real YouTube and shows `This video is unavailable` for the invented IDs, so playback sync cannot be proven offline. To check it, sign the browser in first (its login sync rewrites entry URLs from the feed), then point an entry at a real video in the run DB (`update feed_entries set url='https://www.youtube.com/watch?v=<real id>'`). The fixture answers any ID it does not know with a long transcript, so `Play from` buttons seek the real player: the clicked paragraph gets `aria-current`, the player turns `position: sticky`, and YouTube's own time display matches.
- The embed of an invented fixture video ID takes focus once it loads, so `ArrowRight`/`ArrowLeft` on those entries go to the iframe and never step. Drive `step` from a blog or newsletter entry; a real video ID leaves focus on the page.
- `exampleBusy` puts the server's YouTube client in a 15-minute cooldown, so drive it last: every transcript fetch after it answers `502` until the cooldown ends. Stored transcripts are still served.
- Tenant checks for another reader's entry live in [tenant-isolation](./tenant-isolation.md).
