# Browser extension: design and security model

Status: draft for the fork (`feat/firefox-extension`). Scope of the first version: Firefox on macOS; fills, saves and syncs.

## Goal

Fill and copy logins in Firefox and unlock with Touch ID **without the GoVault app running**. The official Bitwarden extension can only use biometrics through the running, signed-in desktop app.

## Architecture

```
Firefox extension (MV3)  ──native messaging (stdio)──▶  govault-nm  ──reads──▶  vault_<account>.enc.json
 popup, content script                                   Touch ID (LocalAuthentication)
 background event page                                   user key in the login Keychain
```

- **Extension**: Asks for items matching the active tab, shows them in the popup, and fills or copies one value at a time. It never holds the user key or the decrypted vault.
- **`govault-nm`** (`cmd/govault-nm`): Firefox starts this native messaging host on demand. It reads the encrypted snapshot that the GoVault app keeps in its data directory and unlocks it with `state.Service.UnlockWithUserKey`. When the app is closed, it syncs the snapshot with the app's saved sign-in (see *Sync and the running app*).
- **GoVault app**: Keeps syncing the snapshot. While it runs, it offers the host a local link that shares its lock state and runs syncs for it.

## Trust boundaries and threats

| Threat | Mitigation |
|---|---|
| Another extension talks to the host | Firefox starts the host only for the IDs in `allowed_extensions` of the host manifest. |
| A web page asks the extension for secrets | Only the extension's own pages and its content script on the active tab send requests. The host matches every request against the tab's URL with GoVault's URI rules (`internal/vaultcore/uri`) and answers only for matching items. |
| A page fills in its own hidden fields | Fill only on an explicit user action (popup click or keyboard shortcut), never on page load. Check that the target field is visible and in the top frame or a same-origin frame. |
| Phishing look-alike domains | Base-domain matching by default (Bitwarden semantics); exact or host matching as configured per URI. |
| Another local process reads the key | The user key sits in a login Keychain item whose access list names `govault-nm` only. Without a Developer ID it is not hardware-bound; protection equals that of the current GoVault releases (app-gated Touch ID, see `docs/architecture.md`). |
| Another process connects to the app link | The socket `browser.sock` is mode 0600 in the user's data directory. The app checks the peer's code signature from the kernel's audit token: identifier `dev.govault.browser` and the same certificate leaf as the app. Builds without a certificate signature start no link. The host only connects to a socket owned by the current user. |
| Malware running as the user | Out of scope, as for every password manager without hardware isolation. |
| A long-lived unlocked host | The host locks after an idle timeout (default 15 min), when the screen locks or the Mac sleeps, and when Firefox closes the port. Lock zeroes the key. |
| Message flooding or oversized input | Requests over 64 KiB are rejected; the host handles one request at a time. |

## Lifecycle (finding for roadmap step 3.2)

Firefox runs MV3 background scripts as a non-persistent event page that unloads after about 30 s idle. Reports indicate that an open `connectNative` port keeps it alive, but this is not documented. The design therefore does not rely on it:

- The background page opens the port when it loads and keeps it open, so that the toolbar icon can follow the lock state (a padlock while locked).
- If the host process ends, the vault is locked; the next request asks for Touch ID again.

Sources: [Moderok: Firefox MV3 uses an event page](https://moderok.dev/blog/firefox-manifest-v3-event-page-vs-service-worker/), [misterdownloadmanager PR #2634](https://github.com/anefzaoui/misterdownloadmanager/pull/2634) (measurements on Firefox ESR 115), [perfect-offline-translator issue #9](https://github.com/wilderko/perfect-offline-translator/issues/9).

## Protocol

Native messaging frames: a 32-bit length in native byte order (little-endian on every supported platform), then UTF-8 JSON. Each request carries an `id` that the response repeats.

| Request `type` | Response | Version |
|---|---|---|
| `ping` | `{version}` | 1 |
| `status` | `{locked, unlocked, accounts: [{id, email, server, lastSync, touchId}]}` | 1 |
| `unlock` `{account?, password?}` | status. With `password`: unlocks and saves the user key for Touch ID. Without: Touch ID, then the saved key. | 1 |
| `lock` | status; zeroes the key | 1 |
| `forget` `{account}` | status; deletes the saved key (Touch ID off) | 1 |
| `items` `{url}` | `{items: [{id, name, username, hasPassword, hasTotp, reprompt}]}`: logins whose URIs match `url` | 1 |
| `search` `{query}` | `{items: [...]}` as `items`, plus `host`: logins whose name, username or URIs contain `query` (at most 50) | 1 |
| `secret` `{item, url, field, anyPage?}` | `{value}` for `username`, `password` or `totp`. Only if `item` matches `url`, unless `anyPage` is set. | 1 |

The background page fills `url` from the active tab itself; the popup cannot name another page. It sets `anyPage` only for copying from the popup, never for a fill.

| `overview` | counts per type, favorites, folders, queued logins | 1 |
| `browse` `{category}` | items of `favorites`, `type:<n>` or `folder:<id>` (`folder:` = none) | 1 |
| `detail` `{item}` | the item's fields as `{key, label?, value?, secret, blocked?}`; secret values left out | 1 |
| `check` `{url, username, password}` | `{state: known/changed/new, item?, name?}` for the save bar | 1 |
| `save` `{url, username, password, item?}` | queues a new login, or new credentials for `item`; `{item}` | 1 |
| `formValues` `{item}` | `{kind: card/identity, values}`: everything a card or identity fills, secrets included; refused with re-prompt | 1 |
| `sync` | status plus `via`: `app` (the running app was asked to sync; waits up to 30 s for its report) or `helper` (synced here with the app's saved sign-in, waiting up to 70 s). `lastSync` is the last successful sync, also one that found nothing new; errors `sync_failed`, `sync_slow`, `no_sign_in` | 1 |
| `generate` `{options}` | `{value}`: a password or passphrase; works while locked | 1 |

The host also sends `{event: "state", result: {locked}}` without an `id` whenever the vault is locked or unlocked, including locks the extension did not ask for (the app locked, idle timeout).

### Sync and the running app

**App closed (3.10).** The host signs in with the refresh token that the app saved in the login Keychain (service `dev.txchen.govault`). `state.SavedSignIn` reads it only when a sync needs it, so unlocking does not touch it. The host syncs at unlock, after `save`, and at most every 5 minutes on `status`; it then uploads queued logins (`pending.Upload`). A rotated refresh token is written back to the same Keychain item. The first read asks once for Keychain access; choose *Always Allow*.

**App running (4.6).** The app listens on `browser.sock` (`internal/vaultcore/applink`). It sends its state on connect and on every change: on unlock with a copy of the user key, on lock without. The host then unlocks or locks with it ("lock together"); it does not lock on idle while the app is unlocked. The other way round works too: when the user unlocks in Firefox, the host sends the app an `unlock` with the user key, and a `lock` when the user locks there. The app accepts the key only for the account it shows, only while it is locked, and only if the key opens that vault; a wrong key leaves the lock screen unchanged. The host's idle lock is not passed on. While connected, the host asks the app to sync instead of syncing itself, and reloads the snapshot when the app reports `synced`. This keeps one writer of the refresh token.

Known limits:

- If the app starts while the host is syncing, both may use the refresh token at once. If the server has rotated it, one side has to sign in again.
- macOS treats a running process whose program file was replaced (an update or rebuild) as no longer validly signed, so the app refuses it. The host therefore exits within 5 s once its file changes; the extension then starts the new program (at most once per 30 s).
- The app and the host write the snapshot with atomic renames. If both write at once, the last one wins; the next sync restores the lost changes.

### Saving without the app

`save` encrypts the login with the vault's user key (`state.Service.SealLocal`, an EncString like the server's) and writes it as one file to `browser-pending/<account>/<id>.json` in the app's data directory (`internal/vaultcore/pending`). One file per login means the host adding and the app removing never rewrite the same file. Queued logins are laid over the snapshot at once, so they fill before they reach the server. After each successful sync the app, or the host while the app is closed, uploads them (`pending.Upload`): a new login, or the new username and password of an existing item (the old password goes to its history); an item deleted meanwhile becomes a new login. Each file is removed once the server has it; failures stay queued for the next sync.

`capture.js` runs in every web page's top frame (`<all_urls>`). On a submit, a click on a button or Enter in a field, it reads the username and the (new) password and sends them to the background page, which keeps them in memory for that tab for two minutes. If `check` says the vault lacks them, the background page injects `savebar.js`, also again after the next page has loaded. The bar sits in a closed shadow root, ignores synthetic clicks and never receives the password. Nothing is captured while the vault is locked.

### Cards and identities

When the popup opens, the background page asks `fill.js` whether the top frame has a payment form (a card number field) or an address form (two of name, street, postal code, city). If so, the popup lists cards or identities first; a click fills them. Field detection (`pickFormFields` in `fields.js`) uses `autocomplete` first, then names, labels and placeholders in English and German, and fills `select` lists (month, year, country) by value or text. Cards and identities belong to no site, so the user's click is the only check; cards are not filled into plain-HTTP pages. 

### Frames and single-page applications

Fills, form detection and the generator go to every frame of the tab, one at a time; frame addresses come from `webNavigation.getAllFrames`, never from the frame. `frames.js` decides which frames may take what:

| Values | Frames |
|---|---|
| Login | any web frame, but the host releases a value only if the item matches that frame's own address (`secret` with the frame URL) |
| Identity, generated password | frames of the tab's site (registrable domain, approximated by `siteOf`) |
| Card | the tab's site, plus HTTPS frames of known payment providers (Stripe, Adyen, Braintree, PayPal …); a split card form fills each field frame |

The popup lists the logins for the tab and for its frames. `capture.js` runs in all frames, so sign-ins in embedded frames are offered for saving under the frame's address; the save bar stays in the top frame. Inputs inside shadow roots, open or closed, are found (`collect` in `fields.js`), and a fill sends keydown, input, keyup, change and blur, composed across shadow roots, so framework-managed fields take the value. A URL change without a page load (single-page applications) shows the save bar again.

### Filling

Fill runs only on a click in the popup. The background page injects `fields.js` and `fill.js` into the frames of the active tab that the frame policy allows (see above). The script first reports which fields the page has; the background page then asks the host for those values only, with the tab's address, so the host refuses items for other sites. Before filling, the script checks again that the frame is still on that origin. Passwords are not filled into plain-HTTP pages other than localhost. Field detection (`fields.js`, tested with `node --test extension/firefox/test`) skips hidden, disabled, search and new-password fields. Items with master-password re-prompt and items whose password the organization hides return `username` only. The host locks itself after 15 minutes without a request and whenever Firefox closes the port.

The user key lives in a login Keychain item of its own (service `GoVault Browser`, account `userkey:<id>`), apart from the app's. The host never signs in or syncs: it reads the snapshot the app last wrote.

Errors: `{id, error: {code, message}}`. Codes: `locked`, `not_enrolled`, `no_account`, `wrong_password`, `touchid_cancelled`, `touchid_failed`, `touchid_unavailable`, `not_found`, `reprompt`, `hidden`, `bad_field`, `unknown_type`, `bad_request`, `failed`.

## Signing without a Developer ID

- `govault-nm` is signed with a self-created code-signing certificate, so the Keychain access list survives updates (roadmap 3.3).
- The extension is signed as "unlisted" through addons.mozilla.org (free).

## Installation

The helper ships inside the app bundle (`GoVault.app/Contents/MacOS/govault-nm`, added and signed by `scripts/build-app-local.sh`). **Settings → Browser → Firefox extension** writes or removes the user's native messaging manifest (`internal/nativemsg/firefox.go`); a registration of another helper, such as a development build, is shown and left alone when the switch is turned off. When the app starts and the registered helper no longer exists (the app was moved), it points the registration at its own helper.

The extension is signed by Mozilla on the unlisted channel; see [extension/firefox/README.md](../extension/firefox/README.md). It declares `data_collection_permissions: none`: it sends data only to the local helper.

