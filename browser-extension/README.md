# Browser Engine — packaging notes

The extension logic (`background.js`, `content-script.js`, `capture.js`,
`allowlist.js`, `messages.js`) is shared across every target browser. Only
the manifest differs, because Chromium and Firefox implement Manifest V3
background contexts differently.

## Chrome, Brave, Comet, and other Chromium-based browsers

Use `manifest.json` as-is. These browsers implement MV3 the same way Chrome
does (a real background *service worker*), so no changes are needed. Package
by zipping the directory contents (with `manifest.json` present) and loading
it via the browser's extensions page, or submit to the Chrome Web Store /
the equivalent Chromium store for the target browser.

Enterprise policy push (the local capture token, `managed_schema.json`) uses
Chrome's `ManagedConfiguration` policy, set via GPO ADMX templates or Google
Admin console — the same mechanism on any Chromium browser that supports
Chrome enterprise policies (Brave and Comet both do).

## Firefox

Use `manifest.firefox.json` — rename or copy it to `manifest.json` when
packaging for Firefox (a packaging step picks the right file per target; the
two are not meant to coexist in one build). The differences from the Chrome
manifest:

- `background.scripts` (a classic background page) instead of
  `background.service_worker` — Firefox's MV3 implementation doesn't run
  background scripts as a real service worker, so `background.js`'s
  `importScripts("messages.js")` call (a service-worker-only API) would
  throw there. `manifest.firefox.json` instead lists `messages.js` ahead of
  `background.js` in `background.scripts`, so it's already in scope by the
  time `background.js` runs; `background.js` itself guards the
  `importScripts` call behind `typeof importScripts === "function"` so the
  same file works unmodified on both.
- `browser_specific_settings.gecko.id` — Firefox requires a stable
  extension ID for a non-Store (enterprise) install; Chromium browsers
  don't use this field.

Enterprise policy push differs from Chrome: Firefox reads extension-managed
storage from the `3rdparty` block in `policies.json` (deployed via the
Firefox ADMX templates on Windows), keyed by this extension's
`browser_specific_settings.gecko.id` — not Chrome's per-extension
`ManagedConfiguration` schema mechanism, even though the extension-side API
(`chrome.storage.managed` / `browser.storage.managed`) is the same call.

## Opera

Opera supports installing Chrome extensions directly (including from the
Chrome Web Store), so `manifest.json` works unmodified for a manual/sideload
install. What Opera does **not** reliably support is Chrome's
`ManagedConfiguration` enterprise policy mechanism used to push the local
capture token — without it, the extension has no way to authenticate to the
agent's local capture API, so browser-sourced detection silently can't work
in a managed Opera deployment.

**Fallback for Opera specifically:** don't attempt to force the browser
extension there. Rely on the endpoint agent's own network-signal detection
(Module 1) as the coarser, agent-level substitute — it won't catch
in-browser typed text the way the extension does, but it still detects that
an AI tool's domain was reached from the endpoint. Document this gap to
admins rather than presenting Opera as fully covered.
