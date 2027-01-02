# Private newsletters

Each reader gets one private email address on the newsletter domain, made of memorable words (`newsletters/addresses.go`). Mail sent to it arrives through the PostShiba webhook, is stored privately (never on the PDS), grouped into sources by sender, and shown in the digest, the Sources page and the reader. Remote images stay blocked until the reader allows them for a message. Stopping a source deletes its unsaved messages (SPEC.md, Private Newsletter Data).

Help article: none

## Sub-features

- `address` every signed-in page provisions the address and shares it as `auth.user.newsletterAddress` (`readers/profile.go`); `POST /newsletters/address` provisions it too, and a second call keeps the same address.
- `webhook-receive` `POST /webhooks/postshiba` (`newsletters/webhook.go`) accepts signed mail for a known address as a receipt and queues its processing; mail to an unknown local part is dropped with `204` and the log line `newsletter webhook dropped a message with no known recipient`.
- `sources` `GET /sources/newsletters` returns `{active, stopped}` sources; `GET /sources/newsletters/{id}` renders `Sources/Newsletter` with `source` and its `entries` (`handlers/newslettersources`).
- `source-edit` `PATCH /sources/newsletters/{id}` with any of `title`, `primary`, `tags`; fields it omits keep their values. A blank title or a tag over 64 characters comes back as `errors.title` or `errors["tags.<n>"]`.
- `stop-enable` `POST /sources/newsletters/{id}/stop` moves a source to `stopped` and deletes its unsaved messages; `DELETE /sources/newsletters/{id}/stop` moves it back and accepts only mail that arrives afterwards.
- `remote-images` a message with remote images starts blocked; `POST /newsletters/messages/{id}/images` allows them for that message.
- `move` `POST /newsletters/messages/{id}/move` with exactly one of `sourceId` or `newSourceTitle`.
- `save` `POST /newsletter-saves` with `{messageId}` saves privately and flashes `newsletterSaveId`; `DELETE /newsletter-saves/{id}` removes it; `GET /saves` lists it.
- `ui` the address in the `Add a source` dialog ([subscriptions](./subscriptions.md)) and on `/settings/general` (`resources/js/components/newsletter-address.tsx`); sources on `/sources`; messages in the [entry reader](./entry-reader.md), including `Load images`.
- `unavailable` without a newsletter domain or webhook secret the address is `null` and the webhook answers `404` (`Config.Enabled` in `newsletters/newsletters.go`); every instance has both, so this is code-level only.

## How to reach it

- HTTP: the routes above (`routes/newsletters.go`).
- Webhook: `$V verify:mail $S --to <address>` sends the built-in MIME fixture (HTML, one inline CID image, one remote image) through `newsletter:send` and the signed webhook, then waits for its processing; `--eml FILE` sends your own message.
- Browser: `/sources`, `/settings/general`, the `Add a source` dialog, `/entry/<entrySlug>`.

## Drive and prove

Preconditions:

- Doctor exit `0`, `$V verify:login $S`. `$V verify:inspect $S --out inspect-before`. Do not open the browser or visit a page before the Address step, or the address already exists.

- **Address.** `inspect-before` counts no `newsletter_addresses`. `$V verify:visit $S GET /settings/general --out address`: `component` `Settings/General` and `props.auth.user.newsletterAddress` `<word>-<word>-<word>@newsletter.localhost`; `inspect` now counts one address. `POST /newsletters/address`, then another page visit: the same address.
- **Receive.** `$V verify:mail $S --to <address>`: exits 0 after processing. `$V verify:inspect $S --out inspect-received`: one `newsletter_messages` row for the run account's DID with `has_blocked_remote_images` true and `remote_images_allowed` false, and no `newsletter_receipts` with a `last_error`.
- **Unknown recipient.** `$V verify:mail $S --to nobody@newsletter.localhost`: exits 0, `server.log` shows `newsletter webhook dropped a message with no known recipient`, and `inspect` gains no receipt or message.
- **Sources.** `GET /sources/newsletters --out sources`: one `active` source titled `sample@sender.example` with `issueCount` 1. `GET /sources/newsletters/<id> --out source-entries`: `Sources/Newsletter` with the message in `props.entries`.
- **Edit.** `PATCH /sources/newsletters/<id> --data '{"title":"Example Letters","primary":true,"tags":["example"]}' --out patch`, then `GET /sources/newsletters`: the new title, `primary` and tags. Then `PATCH` with only `{"tags":[]}` (`--out patch-tags`): the title and `primary` are unchanged.
- **Remote images.** `POST /newsletters/messages/<messageId>/images --out images`: no `props.errors`, and `inspect` shows `remote_images_allowed` true.
- **Move.** `POST /newsletters/messages/<messageId>/move --data '{"newSourceTitle":"Example Moved"}' --out move`: `GET /sources/newsletters` lists a new source `Example Moved` with `issueCount` 1 holding the message. `--data '{}'` comes back with `errors.sourceId`.
- **Save.** `POST /newsletter-saves --data '{"messageId":"<messageId>"}' --out save`: `flash.newsletterSaveId`. `GET /saves` lists it with `kind` `newsletter`; `inspect` counts a `newsletter_saves` row and no `saves` row (the save never reaches the PDS).
- **Stop keeps saved messages.** `POST /sources/newsletters/<Example Moved id>/stop --out stop`; `GET /sources/newsletters --out sources-stopped` lists it under `stopped`; the saved message is still in `inspect`. `DELETE /sources/newsletters/<id>/stop --out enable`: back in `active`.
- **UI.** Sign the browser in, `goto /settings/general`: heading `General settings`, textbox `Newsletter email address` holding the address; `screenshot --filename=settings-general.png`. `goto "/sources?view=newsletters"` (the `Newsletters` tab): region `Newsletters` lists `Example Letters` with img `Primary` (a yellow star in the gutter) and the sender `sample@sender.example`; `screenshot --filename=sources-newsletters.png --full-page`.
- **Unsave.** `DELETE /newsletter-saves/<id>`: no `props.errors`, and `inspect` counts no `newsletter_saves` row.
- **Digest.** See [digest](./digest.md): the message appears in `/` for today.
- **Negative.** `GET /sources/newsletters --anon`: `401`. See [tenant-isolation](./tenant-isolation.md) for another reader's messages.

## Evidence

- `address.json`, `mail.log`
- `inspect-before.json`, `inspect-received.json`, `inspect-after.json`
- `sources.json`, `source-entries.json`, `patch.json`, `images.json`, `move.json`, `save.json`, `stop.json`, `sources-stopped.json`, `enable.json`
- `settings-general.png`, `sources-newsletters.png`

## Gotchas

- Delivery is asynchronous: the webhook stores a receipt and the queue worker turns it into a message. `verify:mail` waits for that, so assert after it returns; mail sent another way needs `verify:wait`.
- Stopping a source before the image, move and save steps deletes the message they need; redeliver after resuming if that happens.
- The address domain is always `newsletter.localhost` on a verify instance; the `.env` newsletter settings are overridden.
- Newsletter data lives only in the run database, so `down` removes it with the database; nothing to clean on the PDS.
