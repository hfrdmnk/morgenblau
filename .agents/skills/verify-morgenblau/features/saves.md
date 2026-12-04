# URL saves

A reader saves a web URL (usually an entry's link) for later. The save is a record on the reader's PDS, mirrored into the local index, and listed together with private newsletter saves. Saving the same URL twice returns the existing save.

Help article: none

## Sub-features

- `save` `POST /saves` with `{itemUrl, feedUrl}` (`handlers/saves`, `actions/saves.go`) flashes the save as `saved` `{rkey, tags}`; repeating it flashes the same `rkey`.
- `list` `GET /saves` (`handlers/librarysaves`) lists URL saves (`rkey`, `itemUrl`) and newsletter saves (`kind` `newsletter`, `id`, `entrySlug`, no `rkey`).
- `unsave` `DELETE /saves/{rkey}`.
- `tag` `PATCH /saves/{rkey}` with `{tags}` rewrites the PDS record's tags, keeping its other fields, and flashes `saved` with them; `PATCH /newsletter-saves/{id}` does the same for a private newsletter save, which never reaches the PDS. `GET /saves/tags` suggests the tags on both kinds. Saves carry `tags` in `GET /saves` and in the reader's `savedState`.
- `library` `/library` (`resources/js/pages/Library/Index.tsx`, `handlers/library`) shows the 10 newest saves (Recent) and `/library?view=everything` every save, grouped by first letter, or by site (`&sort=site`) or month (`&sort=time`), filtered by the search in `&q=` (`searchSaves` in `resources/js/lib/library.ts`) (SPEC `<library>`). Its `saves` prop and `GET /saves` give a cached entry's `source`, `contentType` and `minutes`, and a newsletter save's `messageId`, `source` and `minutes`. The reader's `savedState` carries `savedAt`.

## How to reach it

- Browser: the reader's bookmark and end-of-article filing block, see [entry-reader](./entry-reader.md).
- Browser: `/library`, its header links `Recent` and `Everything`, the Everything search (the `Search your Library` icon next to the sort, key `/`), each row's hover actions (`Copy link`, `Remove from Library`; keys `C` and `⌫` on the selected row) and its context menu (right click, or long press on touch).
- HTTP: the routes above (`routes/saves.go`). Visit `/library` first, so the writes return to it.

## Drive and prove

Preconditions:

- Doctor exit `0`, `$V verify:login $S`. An entry URL from the digest (`GET /`'s `props.digest.entries[].url`), or `https://example.com/verify-<slug>` when the change does not care which URL.

- **Save.** `GET /library`, then `POST /saves --data '{"itemUrl":"<url>"}' --out save`: `flash.saved.rkey`. `inspect`: a `saves` row with that rkey and URL.
- **Idempotent.** Repeat the POST: the same `rkey`, still one row.
- **List.** `GET /saves --out saves`: contains the URL. With a newsletter save from [newsletters](./newsletters.md) in place, it also holds that entry with `kind` `newsletter` and no `rkey`.
- **Tag.** `PATCH /saves/<rkey> --data '{"tags":["read-later"]}'`: `flash.saved.tags` holds them; `$SQL -c "select tags from saves"` shows them (`inspect` lists no tags) and `GET /saves/tags` lists `read-later`.
- **Library.** Save eleven digest entries and open `/library`: the header shows `Recent` and `Everything`, and Recent lists the ten newest, each with when it was saved. `Everything` lists all eleven under first-letter headings; `Site` and `Time` regroup them by source and by month. Hover a row: `Copy link` and `Remove from Library` appear; right click shows `Open original`, `Copy link` and `Remove from Library`. `Remove from Library` deletes the row and its `Undo` saves it again with its tags (a new `rkey`; a newsletter save by its `messageId`) (`library-*.png`).
- **Library search.** Tag one save `design` and another `design-notes`. On `/library?view=everything` no search field shows until `Search your Library` (the icon after `Time`) is pressed; it opens a field under the sort row with focus in it, and Esc clears the search and closes the field, returning focus to the icon. On `/library`, press `/`: the URL becomes `?view=everything` and the field opens with focus. Loading a URL with `&q=` opens the field with the query but leaves focus on the page. Type `zurich creme`: only `Grüße aus Zürich, café crème` lists and the count reads `1 of <n> saves`. `#design` lists only the save tagged `design`. Typing `#des` opens tag suggestions `#design` and `#design-notes` (`tagSuggestions` in `resources/js/lib/library.ts`); picking one completes the word, and Esc closes the suggestions before the field. A tag with spaces, `life advice`, is suggested and completes as `#life advice`, which lists only that save even when another save is tagged `life`. Choose `Site`, open the row, and the reader's `Back to library` returns to `?view=everything&sort=site&q=%23design` with the query still in the field. `quokka` reads `Nothing matches “quokka”.` (`search-*.png`).
- **Unsave.** `DELETE /saves/<rkey>`: no `props.errors`; the row is gone from `inspect`.
- **Negative.** `POST /saves --data '{}'`: `errors.itemUrl` `itemUrl is required`. `DELETE /saves/unknownrkey`: `errors.not_found`. `GET /saves --anon`: `401`.

## Evidence

- `save.json` + `.status`, `saves.json`
- `inspect-before.json`, `inspect-after.json`

## Gotchas

- Saves are real writes to the run's own PDS, deleted with it by `down`.
- A newsletter message's public web URL is still saved privately through [newsletters](./newsletters.md), never through this route.
