# The app's UI

This is the UI the Mac app shows in its window. It's a static Svelte 5 app
written in TypeScript and built with Vite. It calls the daemon's API on its own
origin, and its host (the Mac app today) carries those calls to the daemon's
socket. [`src/host/README.md`](src/host/README.md) is the contract between the
page and its host.

## Setup

You need Node at the version in [`.nvmrc`](.nvmrc), and Go for the targets
that build `displacer`. Run everything from the repository root. The Makefile
installs the packages from the lock file on first use (`npm ci`).

## Build and check

```bash
make ui          # build into ui/dist, which the Mac app bundles
make ui-check    # type-check, format-check and unit tests
make e2e         # Playwright tests in WebKit and Chromium
```

Format your changes with `npm run format` in `ui/`. `make ui-check` also
fails if the generated files are stale:

- `src/api/gen/` holds TypeScript types generated from the API's Go types.
  Run `make ui-types` after you change one of them.
- `src/icons/` holds the icon module generated from the Go icon tables. Run
  `make ui-icons` after you change those.

Before your first `make e2e`, install the browsers once:

```bash
cd ui && npx playwright install webkit chromium
```

The end-to-end tests build `displacer` and the UI, then run the UI against
`displacer ui-demo`. That command serves the built UI over a made-up demo
world that nothing can change. The tests need no daemon, containers or
settings.

## Work on it in a browser

`make ui-dev` starts Vite with hot reload on `http://localhost:5173`. Its API
calls go to `displacer ui-demo` on `127.0.0.1:7599` by default, so start that
first:

```bash
make build ui
bin/displacer ui-demo --app ui/dist --listen 127.0.0.1:7599 &
make ui-dev
```

To point it at a real daemon instead, set `DISPLACER_SOCKET` to that daemon's
socket, such as a scratch daemon's `/tmp/dx-cli/ctl.sock`.

To see your build inside the Mac app without rebuilding the app, see
[`macos/README.md`](../macos/README.md).

## Where things are

- `src/App.svelte` and `src/main.ts`: the entry point.
- `src/views/` and the folders named for areas (`overview`, `projects`,
  `machines`, `map`, `activity`, `settings`): the pages.
- `src/api/`: the API client and its generated types.
- `src/host/`: the page's side of the host contract, and the event stream for
  a plain browser.
- `e2e/`: the Playwright tests.
- `../shared/`: drawing and brand code the UI imports.

A new API route the UI calls must also be allowed by the Mac app, in
`macos/Sources/Displacer/AppRoutes.swift`, in the same change.
