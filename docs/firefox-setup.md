# Firefox extension: setup guide

The GoVault extension for Firefox fills in logins, cards and addresses, offers to save new logins and unlocks with Touch ID, also while the GoVault app is closed. This guide sets it up on a Mac. The design and security model are in [browser-extension.md](browser-extension.md).

What you need:

- macOS on Apple silicon or Intel, Firefox 142 or later.
- A GoVault account signed in once in the GoVault app.
- Go and this repository, to build the app (`go` 1.27 or later).

## 1. Create a signing certificate (once)

The app and its Firefox helper must be signed with the same certificate: the app hands its unlock only to a helper signed like itself, and the login Keychain then keeps trusting both after rebuilds. A certificate you create yourself is enough; no Apple Developer ID is needed.

1. Open **Keychain Access** and choose **Keychain Access → Certificate Assistant → Create a Certificate…**
2. Name: `GoVault Local Signing`. Identity Type: **Self-Signed Root**. Certificate Type: **Code Signing**.
3. Choose **Create**, then **Done**.

Check that macOS lists it:

```sh
security find-identity -p codesigning | grep "GoVault Local Signing"
```

## 2. Build and start the app

```sh
scripts/build-app-local.sh
open dist/GoVault-*-macos_*/GoVault.app
```

The script builds the app with the Firefox helper (`govault-nm`) inside and signs both. Move the app to `/Applications` if you like; GoVault follows the move at its next start.

## 3. Register the helper with Firefox

In GoVault, open **Settings → Browser** and turn on **Firefox extension**. Firefox reads the registration when it starts, so quit Firefox (⌘Q) and open it again.

## 4. Install the extension

Install the signed `.xpi` file: drag it onto a Firefox window and confirm. To sign your own copy, see [extension/firefox/README.md](../extension/firefox/README.md#sign-for-permanent-installation). For development, **about:debugging → This Firefox → Load Temporary Add-on…** loads `extension/firefox/manifest.json` until Firefox quits.

The GoVault button appears in the toolbar; ⌘⇧L opens it too. A padlock on the button means the vault is locked.

## 5. First unlock

- **App unlocked:** the extension is unlocked too. Locking or unlocking in either place does the same in the other.
- **App closed:** open the extension and enter the master password once. This turns on Touch ID for the browser; afterwards choose **Unlock with Touch ID**. The Touch ID prompt closes the popup; open it again.
- The first time the helper syncs or uses the app's sign-in, macOS asks whether `govault-nm` may use the Keychain item `dev.txchen.govault`. Choose **Always Allow**.

## Everyday use

- **Fill:** on a sign-in page, open the extension and choose the login, or ⌘⇧L and Enter. Payment and address forms offer matching cards and identities.
- **New password:** **Password generator → Fill** puts it into the page's new-password fields and copies it.
- **Save:** after you sign up or change a password, a bar offers to save the login. Saved logins reach the server with the next sync.
- **Sync:** **Settings → Sync now** in the extension; it shows when the vault was last synced. While the app runs, the app syncs.
- **Lock:** **Settings → Lock now**. The browser also locks after 15 minutes without use, unless the app is unlocked.

## Troubleshooting

| Symptom | Remedy |
|---|---|
| "GoVault helper unavailable" | Turn on **Settings → Browser → Firefox extension** in the app, then quit and reopen Firefox. |
| Settings show "Firefox currently uses another helper" | A development build is registered. Turn the switch on to use the app's helper. |
| App and browser do not lock together | Both must be signed with "GoVault Local Signing" (step 1); rebuild with `scripts/build-app-local.sh`. After a rebuild, quit and reopen Firefox. |
| macOS asks for the Keychain again after a rebuild | Choose **Always Allow**; with a self-made certificate, macOS may ask once per new build. |
| The extension is gone after restarting Firefox | It was loaded as a temporary add-on; install the signed `.xpi` (step 4). |
| Sync now reports "No saved sign-in" | Sign in once in the GoVault app. |

## Updates

The app built here is a fork of GoVault with its own additions. `scripts/build-app-local.sh` builds it without the official updater (`-channel none`), because an official package would replace it without the Firefox helper and the certificate signature.

Instead, **Settings → About** looks for new official releases on GitHub, daily if **Look for official releases daily** is on, or at once with **Check for Official Release** (also **GoVault → Check for Updates…**). It only gives a notice; nothing is downloaded. When a release is out, merge the new official code into the fork and run `scripts/build-app-local.sh` again, so the additions stay.
