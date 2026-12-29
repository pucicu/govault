# GoVault for Firefox

The popup unlocks the vault through the native host `govault-nm` (master password once, then Touch ID, or together with the GoVault app) and fills the login form of the current page, browses favorites, categories and folders, copies any field, generates passwords and offers to save logins you register or change. Setup guide for users: [docs/firefox-setup.md](../../docs/firefox-setup.md). Design and security model: [docs/browser-extension.md](../../docs/browser-extension.md).

## Set up

1. Build the app with the helper inside and sign both (certificate "GoVault Local Signing", see the main README):

   ```sh
   scripts/build-app-local.sh
   ```

2. Start GoVault, open **Settings → Browser** and turn on **Firefox extension**. This registers the helper in `GoVault.app/Contents/MacOS/govault-nm` with Firefox. If you move the app, GoVault updates the registration at its next start.
3. Install the signed extension (below), or for development load it from `about:debugging#/runtime/this-firefox` → **Load Temporary Add-on…** → `extension/firefox/manifest.json`. Firefox removes a temporary add-on when it quits.
4. Open a site you have a login for and click the GoVault toolbar button. Unlock the app, or enter the master password in the popup once; later, choose **Unlock with Touch ID**.

The first time the helper reads the app's sign-in, macOS asks for Keychain access; choose **Always Allow**.

For development without the app bundle, `scripts/build-nm.sh --install` builds `dist/govault-nm` and registers that instead; `dist/govault-nm uninstall-firefox` removes the registration.

## Sign for permanent installation

Firefox installs only add-ons signed by Mozilla. Signing is free; with the "unlisted" channel the add-on is not published on addons.mozilla.org (AMO), and Mozilla returns a signed `.xpi` file for you to install.

1. Pack the extension:

   ```sh
   scripts/package-extension.sh   # writes dist/govault-firefox-<version>.zip
   ```

2. Sign it, either in the browser or from the command line.

   **In the browser:** sign in at <https://addons.mozilla.org/developers/> with a Firefox account, choose **Submit a New Add-on**, then **On your own** (unlisted), and upload the zip. When asked for source code, answer **No**: the extension is plain JavaScript, not minified or generated. Signing usually takes a few minutes; then download the `.xpi` from the version page.

   **From the command line:** create API credentials at <https://addons.mozilla.org/developers/addon/api/key/> and run

   ```sh
   npx web-ext sign --channel=unlisted --source-dir extension/firefox \
     --ignore-files "test/**" "README.md" --artifacts-dir dist \
     --api-key "$AMO_JWT_ISSUER" --api-secret "$AMO_JWT_SECRET"
   ```

   The signed `.xpi` lands in `dist/`. Keep the credentials out of the repository.

3. Install: drag the `.xpi` onto a Firefox window, or open it with **Add-ons and themes → ⚙ → Install Add-on From File…**. Remove a temporary copy of the extension first.

Each new upload needs a higher `version` in `manifest.json`. The add-on ID (`govault-browser@pucicu.github.io`) must stay the same: the helper registration admits only this ID.

Tests of the field detection: `node --test extension/firefox/test`. Lint as AMO does: `npx web-ext lint --source-dir extension/firefox --ignore-files "test/**" "README.md"`.
