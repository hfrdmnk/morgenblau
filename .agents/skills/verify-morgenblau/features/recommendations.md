# Recommendations

A reader picks up to 25 sources they follow, gives the list an optional title and description, and publishes it as the public `blue.morgen.feed.collection/self` record. Anyone can open `/user/<did>/recommendations` and its OPML; a signed-in reader can follow sources from it, and the new subscription records the list as `via`. Saving with nothing selected takes the page offline (SPEC.md, Sources and Refresh; `actions/recommendations.go`).

Help article: none

## Sub-features

- `editor` the `Recommendations` tab on `/sources?view=recommendations`, described under `recommendations-editor` in [subscriptions](./subscriptions.md); `PUT /sources/recommendations` (`handlers/recommendations`).
- `public-page` `GET /user/<did>/recommendations` renders `Recommendations/Show` with `did` and `recommendations` `{name, description, handle, did, sources}` and a `Link: <…/recommendations.opml>; rel="blogroll"` header; `GET /user/<did>/recommendations.opml` serves the list. Both answer `404` for a DID with nothing published (`routes/recommendations.go`).
- `follow` `Follow <title>` and `Follow all` on another reader's page post `POST /user/<did>/recommendations/follows` (`handlers/recommendationfollows`, `FollowRecommendations`), which subscribes like any add and stores the list's record as `via_uri` and `via_cid` on the subscription.

## How to reach it

- Browser: `/sources`, then the `Recommendations` tab; `Open public page` once published; `/user/<did>/recommendations` for any DID.
- HTTP: the routes above. Visit `/sources?view=recommendations` first, so the `PUT` returns to it.

## Drive and prove

Preconditions:

- Doctor exit `0`, `$V verify:login $S`, browser signed in. Follow three fixture feeds with titles (`POST /sources` with `$F/feeds/valid.xml`, `atom.xml` and `latin1.xml`, as in [subscriptions](./subscriptions.md)) and `$V verify:wait $S`.

- **Unpublished.** `GET "/sources?view=recommendations" --out recs-page`: `props.recommendations` `{"published":false,"selected":[]}`; `/user/<did>/recommendations` and `.opml` answer `404`. On the tab: heading `@<handle>’s Recommendations`, a disabled `Save and publish`, `Edit`, `0 of 25 sources selected`, `Search your sources` and one checkbox per feed; the link field reads `Only you can see this page` (`recs-editor.png`).
- **Title and description.** `Edit` opens `Title and description`; fill `Title` and `Description`, `Done`: the page shows them, and `GET` still has no `name`, since `Done` only updates the page.
- **Publish.** Tick two feeds (`2 of 25 sources selected`), `Save and publish`: dialog `Publish your Recommendations?`, then its `Publish` toasts `Recommendations published` and the button becomes a disabled `Save`, with `Copy link` and `Open public page` (`recs-published.png`). `com.atproto.repo.getRecord` on the run's PDS (`collection=blue.morgen.feed.collection`, `rkey=self`, `pds.url` in `run/state.json`) holds the title, description and both items, and `collections` mirrors it with an `at://` URI.
- **Public page.** `GET /user/<did>/recommendations --anon --out recs-public`: `Recommendations/Show` with the title, description and both sources; `curl -sD -` shows the `rel="blogroll"` link, and `.opml` answers `200` with one outline per source. As the owner the page shows `Follow all` disabled.
- **Follow from another list.** Arrange a second reader in the run database only and note it in `$E/notes.md`: a `users` row with a placeholder DID, `subscriptions` rows on `$F/feeds/stale.xml` (insert its `feeds` row) and `$F/feeds/valid.xml`, and a `collections` row (`rkey` `self`, an `at://<did>/blue.morgen.feed.collection/self` URI, the CID from the run's own row, and `items` shaped like the run's row). `/user/<second did>/recommendations` lists both with `Follow Example Stale Feed`; clicking it toasts `Source added` and the run account's new `stale.xml` subscription has `via_uri` set to the second reader's list (`recs-followed.png`).
- **Unpublish.** Untick both and `Save`: toast `Recommendations saved`, both public URLs answer `404`, the PDS record keeps the title and description with no items, and the link field reads `Only you can see this page` again.
- **Negative.** `PUT /sources/recommendations` naming a feed the reader doesn't follow: `errors.sources` `You no longer follow one of these sources. Reload the page and try again.` `--anon`: redirect to `/login`. An unknown DID's page and OPML: `404`.

## Evidence

- `notes.md`, `recs-page.json`, `recs-pds-record.json`, `recs-public.json`, `recs.opml`, `recs-public-headers.txt`
- `recs-editor.png`, `recs-confirm.png`, `recs-published.png`, `recs-foreign.png`, `recs-followed.png`
- `inspect-before.json`, `inspect-after.json`

## Gotchas

- The run's account goes private on its first record, so the followed source's subscription lands in its space (`at:space/…`), while the Recommendations record always sits in the public repository.
- Only the run's account can sign in, so the second reader's list exists only as mirror rows; the follow writes only to the run account's PDS.
- The page counts the readers who followed from it only from 10 on (SPEC.md, Sources and Refresh), so a drive with one follow cannot show the count.
