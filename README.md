<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/assets/readme-header-dark.png">
  <img alt="displacer: any machine behind localhost" src=".github/assets/readme-header-light.png">
</picture>

# displacer

Shift your Docker Compose services between machines. Their addresses stay put.

Displacer runs your Compose project on your laptop, on servers you share or on
any mix of them. Shift a running service to another machine and its name and
`localhost` port stay where they were. Nothing that talks to it has to change.

## How it works

- **Stable names and ports.** On your laptop, Displacer owns each published
  port (`127.0.0.1:5432`) and puts a small stand-in proxy under each service's
  name on every other machine in the project. A shift swaps what's behind
  them, so callers never reconnect somewhere new.
- **Services move while they run.** `displacer shift db devbox` gets the image
  ready, holds new connections, copies the volumes and starts `db` on
  `devbox`. If anything fails before it's ready, `db` goes back where it was
  with its data. `displacer offline` brings everything home before a flight.
- **Servers only connect out.** One `displacer` binary is the laptop's daemon,
  a server's agent and an optional hub. Your laptop listens on nothing. A
  server behind NAT can listen nowhere and join a hub instead. A link goes
  direct, hole-punched or through a relay, and carries TLS end to end.
- **Worktrees and coding agents.** Each git worktree gets its own copy of the
  services it changed and shares the rest. An MCP server tells coding agents
  what's running and where.
- **Docker is the state.** Containers carry `io.displacer.*` labels, and
  Displacer asks Docker what runs rather than keeping its own copy.

It's for development environments, not production.

## Install

On Linux, laptops and servers alike:

```bash
curl -fsSL https://displacer.sh/install.sh | sh
```

It downloads the latest [release](https://github.com/displacer-sh/displacer/releases)
for your machine, checks it against the release's signed manifest and puts
`displacer` in `~/.local/bin` (`/usr/local/bin` as root). The release builds
for macOS, the Mac app, a Homebrew tap and an apt repository are coming.

To build from source, you need Go 1.27 or newer, `git`, `make` and Docker:

```bash
git clone https://github.com/displacer-sh/displacer
cd displacer
make install          # builds displacer and puts it in ~/.local/bin
make app              # optional, on a Mac: the menu bar app in bin/Displacer.app (also needs Node and the Xcode command-line tools)
```

Put `~/.local/bin` on your `PATH` if `make install` says it isn't. For a Linux
server, `make build-linux` builds `bin/displacer-linux-amd64` and
`bin/displacer-linux-arm64`.

A build from source is the open core. It has everything one person needs.
Joining a team of two or more people (`invite`, `join`, `people`) comes with
the release builds.

## Quick start

The [`example/`](example/) project has three services: Postgres, a small HTTP
service called `other`, and `api`, which calls `other`, checks it can reach the
database and is published on `localhost:18080`.

You don't need a second machine to try it. An agent and your laptop's daemon can
share one Docker engine if each has its own config directory and node name.
Start an agent in one shell:

```bash
DISPLACER_CONFIG_DIR=/tmp/dx-agent displacer agent --listen 127.0.0.1:7443 --name devbox
```

It prints a one-time join code and six words. In another shell, add it and
start the project:

```bash
export DISPLACER_CONFIG_DIR=/tmp/dx-cli DISPLACER_NODE=laptop
displacer machine add devbox 127.0.0.1:7443 CODE   # check the six words match
cd example
displacer up
curl localhost:18080/
```

Now move `api` to the agent and ask again:

```bash
displacer shift api remote
curl localhost:18080/
displacer ps --all
```

The URL didn't change. Clean up with `displacer down` and `displacer daemon
stop`, then stop the agent with Ctrl-C.

With a real server, install displacer there, run `displacer agent` and add it
from your laptop:

```bash
displacer machine add devbox devbox.local:7443 <code>   # check the six words match
displacer shift db devbox                               # db and its data go to devbox
displacer shift db local                                # and back again
```

`localhost:5432` keeps working the whole time, and so does `db:5432` from every
other container.

## Docs

The user docs are at [displacer.sh/docs](https://displacer.sh/docs/):

- [Getting started](https://displacer.sh/docs/getting-started/)
- [Servers](https://displacer.sh/docs/servers/), [Worktrees and databases](https://displacer.sh/docs/worktrees/), [Coding agents](https://displacer.sh/docs/agents/), [Teams](https://displacer.sh/docs/teams/)
- [The Mac app](https://displacer.sh/docs/mac-app/), [Images, memory and sleep](https://displacer.sh/docs/resources/), [Security](https://displacer.sh/docs/security/)
- [Configuration](https://displacer.sh/docs/configuration/), [CLI](https://displacer.sh/docs/cli/), [Troubleshooting](https://displacer.sh/docs/troubleshooting/)
- [How Displacer works](https://displacer.sh/docs/how-it-works/), [Performance](https://displacer.sh/docs/performance/)

## Status

Early. 0.1 is the first release, and it changes fast. Your laptop and your
servers can run different releases. Each machine shows its version, and
Displacer turns off anything a server's version can't do yet.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). To report a security problem, see
[SECURITY.md](SECURITY.md). Everyone taking part follows the
[Code of Conduct](CODE_OF_CONDUCT.md).

## License

Displacer is open source under the [Apache License 2.0](LICENSE). A team of one
is free. Teams of two or more people will be a paid service.
