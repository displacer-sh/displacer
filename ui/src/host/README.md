# The host contract

The UI is a static page. What shows it, the Mac app's window today, is its
host. This is everything the two agree on, so a host can be written for
another platform without reading the UI.

## Loading

The host serves the built `ui/dist` at its own origin. Any path that names
no file answers `index.html`: the UI routes on the client. The Mac app
serves it as `displacer://app/` (`macos/Sources/Displacer/AppScheme.swift`).
HTML carries the CSP `default-src 'self'` with `img-src 'self' data:`; the
build inlines no script or style.

## Requests

The page calls the daemon's API on its own origin: `/v1/…` (public) and
`/app/v1/…` (the app's own). The host forwards them to the daemon's control
socket and answers with the daemon's status, `Content-Type` and body. It
forwards only an allow-list (`macos/Sources/Displacer/AppRoutes.swift`); any
other API path answers 404 `{"error":"not allowed"}`. A new route the UI
calls goes on that list in the same change.

## Events

The host holds `GET /app/v1/stream` open on the socket and calls
`window.displacer.receive(m)` with each line, parsed: a `StreamMessage`
(`src/api/gen/daemon.ts`) whose `type` is `event`, `snapshot`, `stats` or
`ping`. It reconnects with backoff and stops when the window closes. The page
never opens the stream itself in a host; in a plain browser (development and
tests) it does (`stream.ts`).

## Calls into the page

- `window.displacer.back()` and `forward()`: ⌘[ and ⌘].
- `document.documentElement.dataset.app = "mac"`, set before the page's
  scripts run, says which host it is.
- `html.fullscreen`: the window is in full screen.
- `window.displacer.receive({type: "appUpdate", phase, progress, error})`:
  how an update the page asked for is going (`src/update/store.svelte.ts`).
  `phase` is idle, checking, downloading, extracting, ready, installing or
  failed, and `progress` runs from 0 to 1 while it downloads.

## Calls out of the page

`window.webkit.messageHandlers.displacerApp.postMessage({op, …})` answers a
promise with the app's own preferences and operations. `src/host/app.svelte.ts`
lists them: `get` (answers `startAtLogin`, `daemonAtLogin`, `ops`, the app's
`version` and `build`, and `update`, the install's state as `appUpdate` gives
it), `startAtLogin {on}`, `daemonAtLogin {on}`, `restartDaemon`,
`stopDaemon`, `reveal {path}`, `installUpdate {appcast}` (download and
unpack the update the daemon offered, from its https feed) and
`restartToUpdate` (quit, install, reopen). The two update ops are listed
only in an app that can install, a release build with Sparkle's key. A control whose op isn't in `ops` stays hidden, so an older
app shows what it has. The app's preferences are not daemon routes.
