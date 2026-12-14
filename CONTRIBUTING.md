# Contributing to Displacer

Thanks for helping. This file covers how to build and test Displacer, the
conventions the code follows, the rules for changing the wire protocol, and
how pull requests get reviewed.

For a bug or a feature idea, open an issue first so we can agree on the
approach before you write a lot of code. Security problems go through
[SECURITY.md](SECURITY.md), not public issues.

## What you need

- Go (the version in `go.mod`), `git`, `make` and Docker
- `goimports` (`go install golang.org/x/tools/cmd/goimports@latest`) and
  [golangci-lint](https://golangci-lint.run)
- For the UI: Node, at the version in `ui/.nvmrc`
- For the Mac app: macOS with the Xcode command-line tools

`make help` lists every target.

## Build and test

```bash
make build                 # bin/displacer for this machine
make fmt vet lint test     # what CI runs on every push
```

`make fmt` fails if a file isn't `gofmt`'d and `goimports`'d with
`-local displacer.sh/displacer`. Tests always run uncached (`-count=1`). Some of them drive real git
repositories, and the test cache can't see those change.

If you touched the UI in `ui/` (see [ui/README.md](ui/README.md)):

```bash
make ui-check              # type-check, format-check and unit tests
make ui-types              # after changing a Go type the UI's API uses
make e2e                   # Playwright tests, for anything a page shows
```

If you touched the Mac app in `macos/` (see [macos/README.md](macos/README.md)):

```bash
make app                   # builds bin/Displacer.app with the UI
```

## Check it live

Unit tests don't cover everything. If your change touches the daemon, the
controller, a node or the tunnel, run the real thing. Give each side its own
scratch config directory so you don't disturb a daemon you already have
running. Both nodes share one Docker engine, so they need different names.

```bash
make build
DISPLACER_CONFIG_DIR=/tmp/dx-agent bin/displacer agent --listen 127.0.0.1:7443 --name devbox &
# the agent prints a one-time join code and six words

export DISPLACER_CONFIG_DIR=/tmp/dx-cli DISPLACER_NODE=laptop
bin/displacer machine add devbox 127.0.0.1:7443 CODE
cd example && ../bin/displacer up && ../bin/displacer shift api remote
curl localhost:18080/      # still answers after the shift
```

To check links through a hub, add one and an agent that listens nowhere:

```bash
bin/displacer hub --listen 127.0.0.1:7600 --state /tmp/dx-hub &
# it prints its token
DISPLACER_CONFIG_DIR=/tmp/dx-pg bin/displacer agent --listen "" --hub 127.0.0.1:7600 \
  --hub-token TOKEN --name pg --state /tmp/dx-pg &
# it prints a join code and six words
bin/displacer hub join 127.0.0.1:7600 TOKEN          # as the laptop
bin/displacer machine add pg hub:pg CODE
```

Then shift a service to `pg`. `displacer ps --all` should show its link go
from relay to p2p.

Clean up when you're done: `displacer down`, `displacer daemon stop`, stop the
agent and the hub, and check that
`docker ps -a --filter label=io.displacer.project` shows nothing.

## Layout

```
cmd/displacer/     the entry point; the command tree is internal/cli
internal/          everything else, one package per concern:
                   daemon, controller, node, engine, dockerengine, kube,
                   mesh, tunnel, wire, trust, compose, router, mcp and more
ui/                the Mac app's UI: Svelte 5, Vite and TypeScript
macos/             the macOS menu bar app (SwiftUI, Swift Package Manager)
deploy/            systemd units, the macOS VM setup, Kubernetes manifests
example/           a small Compose project to try Displacer with
scripts/           versioning and the cross-release test
```

## Go conventions

These come up most often in review:

- **Use good, popular libraries.** Cobra for the CLI, compose-go for Compose
  files, the official Docker (moby) client, the official MCP Go SDK. Write by
  hand only what's Displacer's own: the tunnel protocol, placement and
  routing.
- **Docker in one place.** Only `internal/dockerapi` talks to the Docker
  client, and only `internal/dockerengine` uses it. Everything else sees an
  `engine.Engine`.
- **Settings are `DISPLACER_*` variables.** Each one is a field with an `env`
  tag on `config.Config`, validated in `config.Load` and documented in
  `.env.example`. No package reads the environment itself. Constructors take
  what they need, and there's no global mutable state.
- **Context and goroutines.** `context.Context` is the first parameter of
  anything that blocks or does I/O. Every goroutine has an owner that stops it
  and waits for it.
- **Errors.** Handle every error. Wrap it with what you were doing:
  `fmt.Errorf("load config: %w", err)`.
- **Small interfaces,** defined where they're used, with one or two methods.
  Accept interfaces and return structs.
- **Logging.** Use `log/slog` for operators. Print to stdout only for a
  command's own output.
- **Size.** Aim for files of 100 to 300 lines with one concern each, and
  functions under about 60 to 80 lines. Split a file before adding to one
  that's already too big.
- **Tests** are table-driven where there's a table, named
  `TestFunction_Scenario_Expected`. Prefer working fakes over mocks, and use
  `t.Parallel()` where it's safe.
- **Docs.** Every package and exported name gets a doc comment. Keep inline
  comments for what the code can't say on its own.

## Changing the wire

Laptops, agents and hubs can run different releases and still work together.
Keeping that true is a hard rule for any change to `internal/wire` or the
messages nodes send each other:

- **Only add.** New fields are optional. Never rename a field, remove one,
  change its type or give it a new meaning. Add a new field instead.
- **Name new things.** A new method, op, or field whose absence changes what
  happens comes with a feature name in `internal/wire/features.go`. The sender
  checks that the other side has the feature before it sends, and refuses or
  drops it (with a message) if not. It never sends and hopes.
- **Removing takes two releases.** First stop using it, then stop answering
  it.
- **The protocol level goes up only for a real break.** Adding things never
  raises `wire.Proto`.
- **Saved samples check it.** `internal/wire/testdata` holds messages saved
  from earlier releases. Tests fail if the current code can't read them, if a
  field disappears or changes type, or if a new message type isn't listed in
  `sampleTypes`.

Signed team records follow the same idea. A reader refuses a record it can't
fully understand. So a new field that older readers may skip goes under the
body's `optional` key.

`scripts/crossversion.sh OLD_REF` runs an older build against the current
one in both directions, and CI runs it every week.

## Sign your commits (DCO)

Every commit needs a `Signed-off-by` line. Add it with `-s`:

```bash
git commit -s -m "node: wake a sleeping service on its first connection"
```

That line says you agree to the
[Developer Certificate of Origin](https://developercertificate.org): you wrote
the change, or otherwise have the right to submit it under the project's
license, and you understand it's public and kept with your name. Use your
real name and an email you can be reached at. To sign off commits you've
already made, run `git rebase --signoff main`.

## Pull requests

- Keep each pull request to one change. Write the subject as
  `area: what changed`, such as `mesh: retry hole punching after a relay`.
  Say what the change does and why in the body.
- Run `make fmt vet lint test`, plus the UI or Mac checks and the live check
  if your change needs them. Say in the pull request what you ran.
- Add or update tests for what you changed, and update `.env.example` for a
  new setting.
- CI must pass. A maintainer reviews every pull request for correctness,
  wire compatibility, tests and the conventions above, and may ask for
  changes.
- Accepted changes are applied upstream by a maintainer and come back to this
  repository in the next sync, with you kept as the author. So your pull
  request may be closed rather than merged, and that's expected.

By contributing, you agree your work is licensed under the
[Apache License 2.0](LICENSE).
