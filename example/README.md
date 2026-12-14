# The demo project

A small Compose project to try displacer with. It has three services:

- `db`: Postgres, published on `localhost:15432`.
- `other`: a tiny HTTP service that says who it is.
- `api`: the same HTTP service, published on `localhost:18080`. It calls
  `other` and checks that it can reach `db`.

`compose.yaml` is a plain Compose file. `.displacer.yaml` says where each
service runs by default: `api` on this machine and the other two on your
server.

## Try it on one machine

You don't need a second machine. An agent and your laptop can share one
Docker engine if they have their own config directories and node names.
Start an agent in one shell:

```bash
DISPLACER_CONFIG_DIR=/tmp/dx-agent displacer agent --listen 127.0.0.1:7443 --name devbox
```

It prints a one-time join code and six words. In another shell, give the
laptop side its own config directory and name, add the agent and start the
project:

```bash
export DISPLACER_CONFIG_DIR=/tmp/dx-cli DISPLACER_NODE=laptop
displacer machine add devbox 127.0.0.1:7443 CODE   # check the six words match
cd example
displacer up
curl localhost:18080/
```

The answer is JSON from `api` with `other`'s answer inside it and whether
`db` was reachable. Now move `api` to the agent and ask again:

```bash
displacer shift api remote
curl localhost:18080/
displacer ps
```

The URL didn't change. displacer keeps every service's name and published
ports the same wherever it runs. `displacer shift other local` brings
`other` back to this machine the same way.

## Clean up

```bash
displacer down
displacer daemon stop
```

Then stop the agent with Ctrl-C.
