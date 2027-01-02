# Morgenblau Spec

> Product scope, data ownership, and architectural guardrails for v1.
> Brand feeling and art direction live in [BRAND.md](./BRAND.md). Schemas and implementation details live in the files referenced below.

---

<vision>

## A Personal Daily Newspaper

Morgenblau collects sources the reader chooses into finite daily digests. V1 should replace NetNewsWire for everyday reading, without unread counts or pressure to catch up. It is a hosted application for multiple users, each with their own sources and Library.

ATProto provides identity and ownership of supported reading records. Social features are outside v1.

</vision>

---

<v1-scope>

## Release Boundary

V1 includes daily digests, an in-app reader, RSS/Atom and native Standardfeed subscriptions, inbound email newsletters, OPML import/export, and Library saves with tags. Blog posts, YouTube videos, newsletters, and microblog posts are supported. Source tags, save commentary, and custom Views are also part of v1.

The app is responsive and installable as a PWA. Pages render on the server, so opening one needs a network; a page already open keeps what it loaded (see Device copies under Data Ownership). Offline mutation sync is outside v1.

Sharing, algorithmic discovery, following users, public reader profiles, network Library sections, and article social context are excluded. The public reader surfaces are the opt-in following list and a reader's Recommendations, both under Sources and Refresh. Jetstream and network-wide ingestion are unnecessary for this scope. Resolving a pasted URL into a subscribable source is part of adding sources.

</v1-scope>

---

<terminology>

## Glossary

Terms that are easy to conflate. Each line states the distinction; the linked sections and code own the detail.

| Term | Meaning |
|:--|:--|
| Source | What the reader chose to follow, in product copy and routes. A source is followed through a subscription and backed by a feed or a newsletter. |
| Feed | The technical input behind a source: an RSS/Atom URL, a Standardfeed publication, or a generated feed. Feeds and their entries live in the shared catalog. |
| Subscription | One reader's relationship to one source. Feed subscriptions are records in the reader's PDS, in their private space when the reader is private; Postgres only mirrors them. |
| Shared catalog | Feeds and entries stored once and referenced by every subscriber. It may show that someone follows a feed, never who. Newsletter data never enters it. |
| PDS-authoritative | Data whose truth is the reader's PDS (feed subscriptions, URL saves). Write the PDS first, then mirror locally; reconciliation repairs the mirror. |
| Storage mode | Where a reader's subscriptions and URL saves live: public records in their repository, or one private `blue.morgen.personal` space on their PDS. Private is one-way. |
| Server-owned | Data whose truth is Morgenblau's database: newsletters, newsletter saves, generated feeds. Never written to a PDS. |
| Standardfeed | A native ATProto publication (`site.standard.*`). A reader follows a site through RSS or Standardfeed, never both. |
| Sidecar | Morgenblau's metadata record (title, tags, primary) beside a Standardfeed subscription. The `site.standard` record decides whether the subscription exists; the sidecar never does. |
| Digest | The finite set of entries for one day of the reader's local calendar, not the server's. No unread counts, no backlog. |
| Primary source | A reader's preference to show a source first. Not a ranking or social signal. |
| Newsletter | An email source delivered to the reader's private random address. Private even when a message has a public web URL. |
| Hidden feed | A site's own feed that its pages fail to advertise. Discovery finds it, and it is followed like any feed, never generated. |
| Generated feed | A feed Morgenblau builds from the listing page of a site with no feed at all; called a web source in code. Server-owned, one per site, shared by all its readers, served at `/feed/<id>`. |
| Listing page | The page that links to a site's posts, such as a blog index. A generated feed is built from it, never from the posts themselves. A homepage that only teases its posts gives way to the section page it links, such as `/blog`, when that page lists them all. |
| Setup and poll | Setup builds a generated feed once and may ask the model. A poll re-reads the listing through the stored recipe and never calls a model on its own. |
| History | Posts a feed already carries when Morgenblau first fetches it, or a generated feed found at setup. Undated ones are stored without a date: Sources lists them, no digest does. Do not backfill them with the fetch time. An undated post that appears later belongs to the day Morgenblau first saw it. |
| Health | Whether a generated feed currently serves the site's posts: fine, needs attention, or blocked by the site. Shown in Sources, never in the digest. |
| Pointing at a post | A reader's fix for an unsure generated feed: paste one real post and setup rebuilds around it. Because the feed is shared, the rebuild must be confirmed before it replaces what other readers see. |
| Blocked by site | The site refuses honest bots. Morgenblau reports it and never works around it. Distinct from unreachable, which is a network or server failure. |

The Sources page groups RSS/Atom and Standardfeed subscriptions under **Feeds**, and email subscriptions under **Newsletters**. Standardfeed remains an ordinary source in product language; protocol details belong only where they help someone choose how to subscribe.

</terminology>

---

<content-types>

## Digest and Reader

Opening Morgenblau lands on today's digest. New content can arrive during the day; previous days remain available. Skipped days never accumulate into an unread queue. The digest contains only content from sources the user chose.

Digest dates use the browser's local calendar boundaries for every source type, so a selected day means the reader's local day regardless of the server timezone.

A post dated without a time of day (midnight in a feed) takes the time Morgenblau first saw it when a later fetch finds it while that is still its date in some timezone, so a new post sorts by arrival; history and older posts take noon UTC, or the fetch time while that noon is still ahead. `dateOnly` in `app/syncengine/feed_pipeline.go` owns the rule, and `feedEntry.upsert` keeps the placed time on later fetches.

Primary sources appear at the top with distinct presentation. This is a user preference, not a social ranking signal.

A source with several entries on one day shows its latest entry in its place, with the others folded directly beneath it until the reader opens them, so a busy source cannot crowd the day.

**From the past week.** Today's digest ends with a link to `/catchup`, a separate page with at most ten posts from the seven local days before today, newsletters included, so an infrequent source is not lost in a busy week. Each source shows its best post, and a source that publishes less often ranks higher; a primary source is boosted and a post the reader opened is damped. Only opens from before today count, so the list stays the same all day and changes only when the day does. The ranking and its constants live in `app/actions/catchup.go`.

The in-app reader is the default for articles, with an option to open the original URL. A footnote opens in place, under the line that cites it, and the list of notes at the end of the post is left out. YouTube playback and inline microblog rendering are supported. Default content-type filters and custom Views are part of v1.

A link inside a post opens in the reader when it points to another post of the same feed that the reader may open; every other web link opens in a new tab, whatever the publisher set. A text link that leaves the reader carries a small icon. From a post opened through such a link, the back button and `Escape` return to the post that linked it, which the button names, one post at a time, and only the first post leads back to the digest, source or Library it was opened from. `feedLinks` in `app/actions/feed_links.go` decides which links are posts.

HTML is sanitized before storage. Feed-supplied bodies are processed during ingestion; summary-only entries may lazily extract and cache sanitized article content on first open. Native Standardfeed documents use the canonical web page for the reader rather than requiring renderers for each publisher's content format. Documents without a web path may fall back to plain text.

Content classification belongs to ingestion. The fetch pipelines in `app/syncengine/` own classification and entry metadata; reader extraction lives in `app/actions/entries.go`.

</content-types>

---

<feed-sources>

## Sources and Refresh

Readers add feeds by URL, including website feed discovery, YouTube channel resolution, and native Standardfeed publications. The source resolver lives in `app/feedfinder/`. Source titles, tags, and primary status are editable. A reader follows a site through its RSS feed or its Standardfeed publication, never both: the picker disables the other kind, and the server rejects a new add or feed URL change that would create the pair (`rejectCrossKindSite` in `app/actions/subscriptions.go`). Pairs that already exist stay.

Feed content refreshes on login, manual refresh, source addition, and a background sweep. User-triggered work runs asynchronously; adding a source fetches that source. The background sweep refreshes the shared catalog without reconciling user PDS records. Scheduling, duplicate-work guards, and upstream backoff belong to `app/syncengine/` and `app/fetcher/`; generated feeds keep their own poll schedule, repair budget and backoff in `app/websource/`.

Fetch failures remain quiet in the digest. Source management can show fetch health, including last success and muted state; failed sources retry and recover automatically.

OPML import/export covers RSS/Atom subscriptions, including YouTube feeds. It excludes native Standardfeed subscriptions, which remain in the PDS, and email subscriptions. Newsletter CSV export is a possible later addition, outside v1.

**Public following list.** A reader can opt in to publishing their feed subscriptions at `/user/<did>/following.opml` and `/user/<did>/following.json`, for blogrolls and SocialSpec's `following.opml`. It is off by default; the choice is a server-owned setting, not a PDS record, so no lexicon changes. The list is served from the local mirror, so a DID that never signed in to Morgenblau, or has not opted in, gets the same 404: the endpoint reveals neither membership nor the setting, and never fetches a PDS on a visitor's behalf. It holds only PDS-authoritative feed subscriptions, RSS/Atom and Standardfeed; newsletters never appear. OPML lists a Standardfeed source as a `type="link"` outline to its site URL, since a publication has no feed URL. Filters (`tag`, `excludeTag`, `kind`, `excludeKind`, `primary`, `recommended` for the sources on the reader's Recommendations, and `folders` for OPML) narrow the list and never add to it. Responses allow any origin and are briefly cacheable. The handler in `app/handlers/followinglists/` owns the filters and both encodings.

**Recommendations.** A reader can publish up to 25 sources they follow as one `blue.morgen.feed.collection` record under the key `self`. The record always sits in the public repository, also for a private reader whose subscriptions stay in their space. Only followed sources belong in it: unfollowing a listed source in Morgenblau asks for a sync, and every sync drops items whose source the reader no longer follows, also when they unfollowed in another app; until then the page and its OPML skip those items. `/user/<did>/recommendations` serves the page and `.opml` (linked with `rel="blogroll"`) from the local mirror, with the same 404 as the following list for anything not published, including a list Morgenblau hid; a handle Morgenblau already knows redirects to the DID address. Following from the page records the list as `via` on the new subscription, in the sidecar for a Standardfeed source, and the page shows how many readers did so from 10 on. The record carries no order; visitors sort. The reader picks the sources and gives the list an optional title and description on the Recommendations tab under Sources; saving publishes, the first save with sources asks for confirmation, and saving with none selected takes the page offline but keeps the title and description. `app/actions/recommendations.go` owns editing, serving and following.

**Generated feeds.** A site without a feed can still be followed. `app/feedfinder/` first looks for a feed the site hides (anchors, icons, `meta rss-feed`, common paths), then follows the rules under "One blog, one source" to the page that lists the posts; only when none exists does the reader get the offer to generate one. A generated feed is a server-owned web source with an opaque ID, created only by signed-in readers and shared per site, served as RSS at `/feed/<id>`; the reader's PDS record is an ordinary `#rssFeed` subscription to that URL, so no lexicon changes. Older PDS records name `/web/<id>`, so it is a permanent alias: served, polled and recognized as the same generated feed. Never put a target URL in the feed path: that shape is an open proxy. `app/webfeed/` owns extraction, the recipe, the poll, the detector and the repair ladder; `app/websource/` owns storage, the feed endpoint, scheduling and spend limits. A feed reader outside Morgenblau that fetches either URL follows the source as a subscription does: it keeps it polled and out of the sweep.

- Link-only: a generated feed serves title, link, date and a short excerpt. Full text still comes from in-reader extraction, so Morgenblau stays a reader rather than a republisher.
- The first poll is history: undated posts found at setup never fill today's newspaper; a post the site itself dates today appears like any feed's. Later undated posts get the time Morgenblau first saw them.
- A routine poll never calls a model. Claude Haiku 5.5 (`app/claude/`) runs in four places only: the setup judge when the heuristic is unsure, induction when setup finds fewer than three posts (it writes CSS selectors that later polls apply without a model), at most one model repair per site per day, and a weekly check per source. The weekly check can raise an alarm, never close one; its alarm stands until a repair finds a different list, a later check stops doubting, or the reader points at a post. Model spend has a daily budget (`WEB_MODEL_DAILY_USD`).
- One blog, one source: pasting a blog's homepage, listing page, any of its posts or its feed finds the same source, whatever the scheme, `www`, trailing slash or tracking parameters, as long as these links connect them; two blogs on one domain stay two sources. A post leads to a page above it that lists it. A homepage leads to the blog it links on its own site or a subdomain; discovery follows a link to another domain only when it says "Blog" or "Writing", and a generated feed never leaves the pasted site. A homepage that links no blog gets `/blog`, `/writing` and `blog.<domain>` tried last. `app/sitesection/` owns which links count, and `app/fakeweb/` generates the sites the property tests check this on.
- The main feed comes first: when a page offers several feeds, discovery reads them and puts the one that lists the page's own posts first, then the one with the newest posts. A feed the page links beats one found at a guessed address, and a feed that does not answer within a few seconds is listed but not waited for; the order on the page then decides between feeds that fit equally well. A comments feed goes last, and a site whose only feed is comments counts as a site without a feed. JSON that is not a JSON Feed, such as the data link WordPress puts on every page, is never offered. `app/feedfinder/rank.go` owns the order.
- The section page wins: when a pasted homepage teases posts that live under a section it links, or lists too few, setup builds from that section page if it serves a healthy list holding the homepage's posts. Links that appear only in a menu are never posts. A source that moves keeps its ID, so readers only gain history and no PDS record changes (`storeSetup`, `checkSection` in `app/websource/`).
- A listing that builds its post list in the browser gets no generated feed and the reader is told so; Morgenblau does not render pages.
- Health lives in Sources: a generated feed that needs attention says so there and stays quiet in the newspaper. A site that blocks us reads "This site blocks feed readers".
- An honest fetcher: `safehttp.UserAgent` identifies Morgenblau without a generic client token, requests carry the page's own language, and listing pages honor robots.txt at setup and on every poll. Sites that block our fetch get their feed or sitemap, or nothing; Morgenblau never renders them in a browser to get around that.

Skyreader and Glean lists import from the reader's own account: the app's public subscription records and, where the reader's host has Spaces, the private list the app keeps in its own space (`app.skyreader.space.subscriptions`, `at.glean.personal`, both under the reader's DID with the key `self`). Both lists merge by feed URL before the reader confirms, so a feed in both is imported once. Reading the private list needs a grant the reader gives on their host's consent screen, so Morgenblau asks first and sends them there only when they agree (see Identity and Sessions). A host without Spaces, a declined grant, or a list the host will not hand over imports the public list, and the import says which happened. There is no two-way sync: Morgenblau never writes to another app's space. Imported sources are stored like any source the reader adds, in their space or as public records per their storage mode. `PrepareImport` and `PrepareGrantedImport` in `app/actions/imports.go` own the reading and merging.

YouTube subscriptions can also be imported from an extracted Google Takeout CSV as ordinary public feed subscriptions. `parseYouTubeCSV` in `app/actions/imports.go` owns the conversion; the shared source importer owns confirmation, duplicate handling, and PDS writes.

</feed-sources>

---

<newsletter-privacy>

## Private Newsletter Data

Each user receives one random inbound email address for v1, privately mapped to their DID. Replacing or rotating that address is outside v1. The address is neither derived from the DID nor published in the PDS. An address derived from a public identity would be predictable and unnecessarily connect incoming email to that identity.

[`app/newsletters/words.go`](app/newsletters/words.go) generates memorable adjective–animal–place names using cryptographic randomness. Address allocation enforces uniqueness atomically and retries collisions; an assigned address stays stable.

The signed-in reader's profile in [`app/readers/profile.go`](app/readers/profile.go) provisions the address when newsletter delivery is enabled. Subsequent entries reuse it; opening the source picker only reads it.

Giving that address to a publisher is the reader's decision to add the source. The first incoming message automatically creates a private Newsletter source without another approval step. While the source is active, confirmation, welcome, account, and other messages delivered to the address remain readable.

Forwarded mail remains readable and uses structured original newsletter identity when available; otherwise it is grouped under the forwarding sender so the reader can correct that message's attribution, without guessing among quoted messages or silently losing or misassigning content. A correction applies only to that message and does not create a rule for future deliveries.

Newsletter messages belong to the digest date on which they are received, so forwarded or delayed mail is not hidden in an older digest. The reader may also display the original sent date.

Remote images are blocked by default so image requests do not reveal message opens. Loading images is a private per-message choice remembered for that message only; all other messages remain blocked by default. Embedded images display as part of the message. V1 does not include general attachment downloads.

Newsletter addresses, email subscriptions, message content, and Newsletter Library saves are private server-owned data. A save originating from a newsletter remains private even when the message includes a public web-version URL. This is an explicit exception to PDS authority: public records must not expose personal email content, delivery addresses, or personalized links such as unsubscribe URLs.

Stopping a Newsletter moves it to **Stopped newsletters**, where it can be re-enabled. Unsaved newsletter messages are deleted, while saved messages remain in the Library. Future mail that still matches the stopped source is accepted and discarded without storing a new message, avoiding a bounce that could prevent the reader from resuming later; re-enabling affects only future deliveries. A publisher identity change may arrive as a new source rather than matching the stopped one.

**Unsubscribe and delete** is offered once a direct delivery from the source has carried an https `List-Unsubscribe` URL with `List-Unsubscribe-Post: List-Unsubscribe=One-Click` (RFC 8058); a forwarded message's links belong to whoever forwarded it and are never kept. The server sends the one-click POST without following redirects, and deletes the source and its unsaved messages only after a 2xx answer; any other outcome changes nothing and tells the reader. When one-click fails or is not offered, the reader can unsubscribe by hand and then **Delete** the source, which removes it the same way without contacting the sender. Saved messages stay in the Library. A deleted source frees its identity, so later mail from the same sender, whether a late issue or a deliberate re-subscribe, starts a new source.

Newsletter data is scoped to its owner and must never enter the shared feed-content cache. The reader's own device copies may hold their newsletter data, under the device-copy rule in Data Ownership. Newsletters add nothing to the public lexicons.

Owner matching is enforced by both the private service and relational constraints. A newsletter save uses the private path even when its message has a public web-version URL.

</newsletter-privacy>

---

<library>

## Saving

The Library contains the user's own saved entries, with optional commentary and flat, user-defined tags. There is no Shared or Network section.

Saves have no read or archived state. The Library shows two views of the same saves: Recent, the newest few (`RECENT_SIZE` in `app/resources/js/lib/library.ts`), so the reading queue never grows into a backlog; and Everything, every save sorted by title, site or time, and searchable by title, site and tag (`searchSaves` in the same file). Neither view shows counts of what is unread.

URL-based saves are `blue.morgen.feed.save` records. For a private reader they live in their space and are private in fact. For a reader whose PDS cannot keep them private they are product-private: those records are technically public, but Morgenblau does not display another person's saves or derive popularity signals from them. Newsletter saves follow the private newsletter storage rule above, including when the message has a public web-version URL.

</library>

---

<authentication>

## Identity and Sessions

ATProto OAuth is the deployed login mechanism. The Go server is a confidential backend-for-frontend client; browsers never receive PDS tokens. The user's DID is the stable account key. Handles and profile presentation are resolved as needed.

Alpha deployments may restrict admission by DID. `allowlist` in `app/services/services.go` owns the environment policy; it must gate both verified sign-in and existing sessions, before authenticated application work starts. Public OAuth metadata remains reachable. Enabled alpha mode must refuse startup without a valid non-empty allowlist.

Operator usage pages live under `/admin`. The `readers.Admin` route middleware in `app/readers/readers.go` admits only DIDs in `ADMIN_DIDS` there (unset admits nobody) and answers everyone else as if the route did not exist; every admin route registers behind it in `app/routes/admin.go`. They show counts per reader, never feed URLs, titles or newsletter content. `app/tests/feature/admin/` drives every admin route.

Explicitly opted-in local development may sign into a dedicated development account with server-held ATProto credentials, without an OAuth callback. This grants real PDS access, including writes, and must be unavailable outside local mode. `app/atsession/` owns the development gate, in-memory password-session lifecycle, and shared session representation. Password authority must not be represented as an OAuth scope grant. Development sessions do not survive server restart; the shortcut can establish a new session independently.

OAuth session material is encrypted at rest. The browser receives only the framework's session cookie, HttpOnly and secure over HTTPS. Session creation, encryption, refresh coordination, and scope requirements are owned by `app/oauth/` and `app/readers/`.

The Morgenblau permission set `blue.morgen.access` grants the repository records and, beside them, the reader's own `blue.morgen.personal` space with its record types listed, so a token refresh never resolves the space type over the network and a PDS without Spaces ignores the permission. Change it only additively. Standardfeed subscription writes still need their own grant; Standardfeed recommendation writes are outside v1. A missing required grant prompts reauthentication rather than silently falling back to another authority.

Importing another app's private list takes a one-off grant, outside sign-in and outside `blue.morgen.access`: a read-only `space:` scope naming that app's space type, the key `self` and its list's record type, so the host never resolves the space type over the network. The token reads the list once in the request that receives it and is revoked; it is never stored with the reader's session. Hosts refuse a scope the client metadata does not declare, so `/oauth-client-metadata.json` declares these scopes beside the sign-in ones, which sign-in never requests. `ImportLists` in `app/oauth/scopes/` owns the scopes and `app/oauth/grants/` the trip.

</authentication>

---

<sync-architecture>

## Data Ownership

**PDS-authoritative records:** feed subscriptions, URL-based saves and Recommendations belong to the user's PDS. Their Postgres rows are derived indexes, partitioned by user. Reconciliation lists the relevant PDS collections and applies changes locally. A concurrent local mirror write must survive a listing snapshot that predates it; see `reconcileCollection` in `app/syncengine/reconcile.go`.

**Storage mode:** each reader is public or private, decided by a call to their PDS, never by a setting. `SpaceNotFound` means the PDS supports Spaces; `MethodNotImplemented`, an older host's `No service configured`, a refused token or a missing space permission mean it does not. A reader on a PDS with Spaces and no public subscription or save records is private from their first record: the space is created as soon as Morgenblau decides the mode, on their first sync or first write, and every subscription and save, its sync included, reads and writes the space. A reader with public records on a PDS with Spaces can switch, from a banner above today's posts or from general settings; a public reader is checked again on each sync. The switch puts the reader in a moving mode at once: new records and edits go to the space under their existing keys, a delete removes the record from the space or, before it is copied, from the public repository, and reads merge both with the space winning. A queued job then copies every public subscription and save the space lacks under its own key, remembers each key it copied, and deletes a public record once the space lists it or the reader removed the copy. Public records the sync cannot read are deleted without a copy, so no public `blue.morgen.feed.subscription` or `blue.morgen.feed.save` record is left when the switch finishes; `site.standard.graph.subscription` records stay public. A rate limit pauses the job instead of failing it; a failed switch leaves the reader moving and can start again. `app/pds/move.go` owns the moving mode and the job's steps. Private is one-way: a private reader never writes a public subscription or save again, and a write to an unreachable space fails instead of falling back. `DecideStorage` and `ReaderRepo` in `app/pds/storage.go` own the decision and the routing; `atprepo.Private` refuses one commit that would span the space and the public repository. A record that leaves the space during the move has its key remembered first, so its public copy is never read or copied again. When one commit during the move would also delete a record that is still only public, that delete is remembered once the commit lands and left to the job, so the commit stays in the space. Space methods take no `swapCommit` or `swapRecord`, so a private reader's conditional writes (the https rewrite, tagging a save, importing) read the space revision or the record first and write second; in that gap a reader's edit can be overwritten, and an import can create a second subscription to the same feed.

Mutations validate against the lexicon, write to the PDS, then mirror locally. Each mutation request makes at most one PDS commit, either one record or several records in one `applyWrites` transaction, so a reported failure means nothing committed. A customized Standardfeed follow, and removing a Standardfeed follow that has a sidecar, are the exception where the sidecar sits in the reader's space: they take two commits, ordered so that a failed second commit leaves only an orphaned sidecar that reconciliation removes (see Standardfeed subscriptions); `CommitThenMirror` asks for that reconciliation at once. A failed mirror must not report a committed PDS write as a failed mutation; `CommitThenMirror` in `app/pds/pds.go` schedules reconciliation instead. OPML import is the bulk exception: it commits per source and reports each source's outcome.

**https over http:** a feed URL is followed over https whenever its https URL serves a feed. Adding a source, repointing one and preparing an import test the https URL first; the fetch pipeline rechecks an http feed's https URL at most monthly. When a followed http feed passes, the reader's next sync rewrites its subscription and the saves that name it in one `applyWrites` conditioned on the repository head (for a private reader, checked against the space revision just before writing; see Storage mode), then carries the reader's opens and the copied entries over to the https feed. A refused rewrite changes nothing and the next sync retries. `Engine.upgradeToHTTPS` in `app/syncengine/https_upgrade.go` owns it. The only other record write a sync makes drops unfollowed sources from the reader's Recommendations, decided from the reconciled mirror in one `putRecord` conditioned on the record's CID; a refusal leaves it for the next sync. `Engine.dropUnfollowedRecommendations` in `app/syncengine/reconcile_collections.go` owns it.

An authenticated app entry starts a coalesced reconciliation, including for an existing session. It does not force the current page to refresh; navigation reads the committed local state. A `sync_user` job is done only after subscription and save reconciliation have both committed. Feed fetch and sidecar cleanup failures can retry separately. The sync starts fetching the reader's feeds before it reconciles, skips feeds fetched in the last five minutes, and finishes once reconciled and the fetches are done or a few seconds have passed. Each slower fetch keeps going as a `fetch_feed` run, so the digest keeps refreshing until its posts land. `feedFetches` in `app/syncengine/feed_fetches.go` owns the window.

**Standardfeed subscriptions:** `site.standard.graph.subscription` is the existence authority. The Morgenblau subscription record is a lazy metadata sidecar for title, tags, and primary status. Subscribing creates the standard record; a metadata edit may create the sidecar. Reconciliation honors subscriptions made in other apps and cleans up orphaned or duplicate subscription sidecars. The policy lives in `app/syncengine/reconcile_subscriptions.go` and `app/syncengine/reconcile_sidecar.go`.

Creating a customized Standardfeed subscription commits its existence record and metadata sidecar in one PDS transaction when both live in the public repository. For a private reader the sidecar lives in their space and the existence record stays public, since `site.standard` has no private variant, so following takes two commits: the sidecar in the space first, then the existence record. Removing deletes the existence records first, then the sidecar. Either way a failed second commit leaves only an orphaned sidecar, which the next reconciliation removes, and never an existence record that lost the requested metadata. `pds.ApplyWritesInTurn` in `app/pds/pds.go` owns the split and makes it only when the store refuses one commit.

**Shared upstream cache:** RSS sources are keyed by canonical feed URL; Standardfeed sources by publication AT-URI. Multiple user subscriptions can reference one source and its entries. RSS polling follows HTTP cache semantics. Native Standardfeed ingestion reconciles publisher documents, including upstream deletions; RSS entries persist because RSS has no equivalent deletion signal. The pipelines live in `app/syncengine/`. A source nobody follows stops being refreshed at once and is deleted, entries and generated feed included, after a grace that lets a returning reader keep its history; a saved entry keeps its source until read-later gives saves their own copy. `SweepUnfollowedFeeds` in `app/syncengine/scheduled.go` owns the policy.

The shared cache reveals that at least one user has requested a feed, but the API must not expose which other users subscribe to it. Private email data never participates in this deduplication.

**Reading metadata:** the reader app records the first time a reader keeps a post or newsletter open for ten seconds, in `entry_opens`. It is server-owned per-reader metadata for ranking, never written to the PDS, scoped by DID, holding only the kind, the entry slug and the time. An open goes when its entry or message is deleted.

**Device copies:** pages are server-rendered and never cached, so opening one needs the network. JSON lookups that opt in keep their latest answer on the device, newsletter data included, and the service worker keeps the images the reader has seen; both are shown when the network is unreachable. A copy is a cache of a server answer, never an authority: no write reads from it, and every mutation still needs the network. Copies and images are bounded, oldest dropped first. They belong to one signed-in reader: a `401` and the sign-in page, which logout and every sign-in pass through, clear them all. `api()` in `app/resources/js/lib/api.ts` owns the copies, the image cache's name and the wipe; `app/vite.config.ts` owns the service worker.

Morgenblau does not read, write or reconcile share, follow or Standard.site recommendation (`site.standard.graph.recommend`) records, and leaves existing ones untouched.

</sync-architecture>

---

<lexicons>

## Schema Compatibility

The JSON files under `app/lexicons/` are the schema authority; [app/lexicons/AGENTS.md](app/lexicons/AGENTS.md) owns how they change. The share and follow schemas stay in `app/lexicons/` although Morgenblau has no sharing or following features.

Runtime collection constants and validation live in `app/lexicon/`. Subscription and save behavior must stay compatible with existing external records. Morgenblau never migrates, deletes, or rewrites external records to fit its feature set.

</lexicons>

---

<guardrails>

## Guardrails

- Never introduce unread counts, inbox-zero mechanics, infinite scrolling, or pressure to catch up.
- Preserve user isolation, encrypted session storage, PDS-first writes, and safe outbound fetching.
- The stack is Laravel for Go, Postgres, models and the query builder, and Inertia + React. The composition root is `app/bootstrap/app.go`; the database schema lives in `app/database/migrations/` and the models in `app/models/`.
- Production runs on Laravel Cloud with live reader data. Migrations are forward-only (see [app/AGENTS.md](app/AGENTS.md#database)), and external data and lexicon compatibility must be preserved.

</guardrails>
