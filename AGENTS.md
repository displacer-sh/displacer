# Working on Displacer

This section is for coding agents contributing to Displacer itself. Read
[CONTRIBUTING.md](CONTRIBUTING.md) for the full rules. In brief:

## Layout

- `cmd/displacer/` is the entry point. The command tree is `internal/cli/`.
- `internal/` has one package per concern: `daemon` (the laptop's daemon and
  its socket), `controller` (one project's placement, reconcile and moves),
  `node` (runs services and stand-in proxies through an `engine.Engine`),
  `dockerengine` and `kube` (the engines), `mesh` and `tunnel` (links between
  nodes), `wire` (messages on the tunnel), `trust` and `teamlog` (the signed
  team log), `compose` (Compose files), `router`, `mcp` and more.
- `ui/` is the Mac app's UI (Svelte 5, Vite, TypeScript). `macos/` is the
  menu bar app (SwiftUI). `example/` is a small Compose project to try
  things on.

## Checks

```bash
make fmt vet lint test    # always
make ui-check             # after changing ui/; make ui-types after changing an API type
make e2e                  # after changing anything a UI page shows
make app                  # after changing macos/
```

For changes to the daemon, controller, node or tunnel, also run the live
check in CONTRIBUTING.md with scratch `DISPLACER_CONFIG_DIR` directories, and
clean up afterwards.

## Rules

- Only `internal/dockerapi` touches the Docker client, and only
  `internal/dockerengine` uses it.
- Settings are `DISPLACER_*` variables on `config.Config`, validated in
  `config.Load` and documented in `.env.example`. No package reads the
  environment or keeps global mutable state.
- `context.Context` comes first in anything that blocks. Every goroutine has
  an owner that stops it and waits for it.
- Files of 100 to 300 lines, functions under about 60 to 80. Tests are
  table-driven and named `TestFunction_Scenario_Expected`.
- The wire only grows: optional fields added, never renamed, removed or
  retyped. Anything new gets a feature name in `internal/wire/features.go`.
  The saved samples in `internal/wire/testdata` catch a break.
- A service's name and published ports never change when it moves. A stream
  that arrives over a tunnel is delivered to a local container only, never
  forwarded again.
- Commits need a DCO sign-off (`git commit -s`).

<!-- displacer:begin -->
## Services (displacer)

displacer runs this repository's compose services, here or on a server, at
addresses that never change. Its MCP tools are `displacer_*`.

- Don't start your own database, cache or `docker compose up`: they already run.
  Source the env file `displacer_status` names (`<SERVICE>_URL`,
  `<SERVICE>_PORT_<port>`) before a dev server or tests.
- Say what you are about to do and let displacer shift things:
  `displacer_need` with edit, debug or loadtest before working on a service,
  `displacer_done` after. In a git worktree, `displacer_sync` runs your branch's code.
- `displacer_advice` lists what displacer would move and why (data stores and
  heavy services off this machine, forks a worktree no longer needs);
  `displacer_apply` does it.
<!-- displacer:end -->
