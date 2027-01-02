# Sign in and out

A visitor who is not signed in lands on `/login`, which asks for an Atmosphere handle; `Continue` signs in through OAuth on the handle's authorization server and returns to the digest. In local development with a dev login account (a run's own account under `verify:up`), the page also offers `Log me in`, which signs in as that account and opens the digest. Signed-in readers log out from the account menu in the app header, on every app page.

Help article: none

## Sub-features

- `login-page` `/login` renders `Auth/Login` (`handlers/sessions`, `resources/js/pages/Auth/Login.tsx`) with the handle form.
- `anon-redirect` any app page or form post redirects an anonymous visitor to `/login`; JSON lookups and `/api/` routes answer `401` (`readers.Authenticate` in `readers/readers.go`).
- `oauth-sign-in` the handle form's `Continue` posts to `/oauth/login`, the authorization server asks for the password and consent, and `/oauth/callback` (`handlers/oauthcallbacks`) lands on `/`; a run's loopback PDS goes through `oauth/localflow`.
- `sign-in-error` a blank handle, or one whose OAuth start fails, redirects back to `/login` with `errors.handle` (`The handle field is required.` or `Couldn’t start sign-in with that handle. Check the spelling and try again.`), shown under the field; a failed callback lands on `/login?error=callback` (`Sign-in didn’t finish. Try again.`).
- `dev-login` `Log me in` signs in as the run's account (`POST /__dev/login`, `handlers/devlogins`) and lands on `/`.
- `logged-in-redirect` a signed-in reader who opens `/login` gets a `302` to `/` (`readers.Guest`).
- `account-menu` the popover shows the profile and an `Account` navigation (`General`, `Import`, `Export`, see `resources/js/components/account-menu.tsx`).
- `logout` the account menu's `Log out` posts `POST /oauth/logout`, which ends the session and lands on `/login`.

## How to reach it

- Browser: `/login`, or any app path while signed out.
- `Development login` panel on `/login`, button `Log me in` (only when the page's `devLoginEnabled` prop is true, which needs the run's PDS).
- App header (`resources/js/components/app-header.tsx`) on `/`, `/sources`, `/library` and `/settings/*`: button `Open account menu`, then `Log out`.
- HTTP: `GET /__dev/login` reports availability, `POST /__dev/login` signs in (the `verify:login` lever). `verify:oauth` drives `POST /oauth/login` through the callback the way a browser does (`routes/account.go`).

## Drive and prove

Preconditions:

- Instance up. `oauth-sign-in`, `dev-login`, `logged-in-redirect` and `logout` need doctor exit `0`. The run's handle is `pds.handle` in `verify:up`'s output.

- **Login page.** `$V verify:browser $S -- open /login`, then `snapshot`. Heading `Sign in with your Atmosphere account`, combobox `Handle` (it suggests accounts as you type), button `Continue`. `screenshot --filename=login-anon.png`.
- **Anonymous redirect.** `goto /settings`, then `eval "() => location.href"`: ends on `/login`. `GET /sources/feeds --anon --out anon-feeds`: status `401`. `GET / --anon`: `redirect: 302 /login` and `component` `Auth/Login`.
- **Dev login unavailable.** On a doctor-exit-3 run, `GET /__dev/login --anon --out dev-login`: `404`, `GET /login --anon` has `props.devLoginEnabled` false, and `find "Log me in"` on `/login` finds nothing.
- **OAuth sign-in.** On `/login`, `fill "getByRole('combobox', { name: 'Handle' })" "<handle>"`, click `Continue`, and poll `eval "() => location.href"` until it is the PDS's `/oauth/authorize`. `$V verify:browser $S fill-password "getByRole('textbox', { name: 'Password' })"`, click `Sign in`, wait for `snapshot` to show the `Authorize` button (`screenshot --filename=oauth-consent.png`), click it. Poll until the URL is the instance root; `snapshot` shows `Digest date` and `Open account menu`; `screenshot --filename=oauth-digest.png`. `$V verify:inspect $S` counts one more `oauth_sessions` row.
- **Sign-in errors.** With the jar signed out, `GET /login`, then `POST /oauth/login --data '{"handle":""}' --out signin-blank`: `redirect: 302 /login` and `props.errors.handle` `The handle field is required.`; `{"handle":"nobody.invalid"}` (`--out signin-bad`) gives `Couldn’t start sign-in with that handle. Check the spelling and try again.` `GET "/oauth/callback?state=bogus&code=bogus" --out callback-bad`: `redirect: 303 /login?error=callback`, and `goto "/login?error=callback"` shows `Sign-in didn’t finish. Try again.`
- **OAuth into the cookie jar.** `$V verify:oauth $S`, then `GET /settings/general --out profile-me` (`200`, `props.auth.user.handle` the `.test` handle) and `GET / --out digest` (`200`, `component` `Digest/Index`).
- **Dev login.** On `/login`, `find "Development login"` shows the panel; `click "getByRole('button', { name: 'Log me in' })"`. Poll `eval "() => location.href"` until it is the instance root. `snapshot` shows the date navigation `Digest date` and the button `Open account menu` (`digest-signed-in.png`).
- **Signed-in redirect.** `goto /login`: ends on `/`. Over HTTP, after `verify:login`, `GET /login`: `redirect: 302 /` on stderr and `component` `Digest/Index`.
- **Account menu.** `click "getByRole('button', { name: 'Open account menu' })"`, `snapshot`: the popover shows `@<handle>`, the `Account` navigation and `Log out` (`account-menu.png`). `click "getByRole('link', { name: 'Import' })"` lands on `/settings/import`.
- **Logout.** From another app page (`goto /sources`), open the account menu and click `Log out`: ends on `/login`. `goto /`: ends on `/login`. After dev login in both, `GET /sources/feeds --out after-logout` is `401`: the jar's Laravel session rode the same dev PDS session, which the logout ended. After OAuth, the browser and `verify:oauth` hold separate PDS sessions: logout drops one `oauth_sessions` row and the jar still gets `200`.

## Evidence

- `login-anon.png`, `anon-feeds.json` + `.status`, `dev-login.status` (on anonymous runs)
- `signin-blank.json`, `signin-bad.json`, `callback-bad.json`
- `oauth-consent.png`, `oauth-digest.png`, `profile-me.json`, `digest.json`
- `digest-signed-in.png`, `account-menu.png`
- `after-logout.status`

## Gotchas

- `Log me in` renders only when `devLoginEnabled` is true: `APP_ENV=local` and a dev login account (`DevLoginEnabled` in `handlers/sessions`); `up` sets `DEV_LOGIN_ENABLED` only when it started the run's PDS (doctor exit `0`).
- The browser and the cookie jar keep separate Laravel sessions, so sign in in each. A dev login reuses the server's one dev PDS session while it is valid (`LoginDev` in `atsession/dev.go`) and stores it in `oauth_sessions`, so logging out in either ends it for both. OAuth sessions are one per sign-in.
- Runs sign in as the loopback public client (`oauth/config/`); the confidential client and its metadata document are not exercised.
- `up` points the run's PDS at the working tree's `blue.morgen` lexicons (`PDS_LEXICONS` in `commands/verify_up.go`), so the consent screen shows the `Morgenblau` permission set with its detail, not the raw repo permissions.
- `Continue` with any handle but the run's starts OAuth on that account's real server. Drive only the run's handle.
- Typing in `Handle` sends the text to the public typeahead in `TYPEAHEAD_SEARCH` (`resources/js/pages/Auth/Login.tsx`), so an OAuth drive shares the run's throwaway `.test` handle off-machine; without network the field just shows no suggestions.
- The authorization server always asks for consent from a loopback client, so every OAuth sign-in passes the `Authorize` screen.
