# Datastore engines

A worktree gets its own data without its own server. The base runs each data
store once. When a worktree forks a service that uses one, displacer makes
that worktree its own store on the same server. Which kind of store depends
on the engine:

| Engine kind | One worktree gets |
|---|---|
| SQL | a database |
| object store | a bucket |
| broker | a topic prefix |

The worktree's store starts as a copy of the base's or empty. displacer
rewrites the forked service's environment to name it. The server's address
never changes.

An **engine** teaches displacer one kind of server. It is one Go package in
this directory plus one line in `engines/engines.go`. This guide covers
everything you need to add one.

## What the compose file says

```yaml
services:
  db:
    image: mysql:8.4
    environment:
      MYSQL_DATABASE: app
      MYSQL_ROOT_PASSWORD: pw
    x-displacer:
      database: {}            # engine inferred from the image
      # database:
      #   engine: mysql       # or say it
      #   mode: copy          # the engine's default, else copy, fresh or shared
      #   name: app           # default: what the environments say
      #   env: [APP_DB]       # more variables that name the store
      #   options: {}         # engine settings its package doc lists
```

## The interface

`datastore.go` holds all of it. An `Engine` says:

| Method | What it answers |
|---|---|
| `Info()` | name, title, kind, the images it is inferred from, the client port, what a worktree gets (`Unit`), the modes it can start a store in (default first), the variables that name a store |
| `Defaults(server, clients)` | the store, user and password the image would use, from the server's environment and, for what only clients say (an access key, a topic prefix), the environments of the services that use it |
| `OverlayName(base, instance)` | the worktree's store name: stable, unique, never the base |
| `Owns(base, name)` | could `OverlayName` have made this? Prune drops what it owns, so say false when unsure |
| `Rewrite(value, from, to)` | a client setting (usually a URL) pointed at another store's ref |
| `HostEnv(config, port, ref)` | `KEY=value` lines for the worktree's env file: a URL, an endpoint and a key, or nothing |
| `Admin(server)` | the thing that does the work on one running server |

An `Admin` has four methods: `Wait`, `List`, `Create(name, from)` and
`Drop(name)`. The doc comments in `datastore.go` are the contract. Read them
before you start.

**Names and refs.** A store's *name* is displacer's. `OverlayName`, `List`,
`Owns`, `Drop` and prune all use it. Its *ref* is what a client writes,
and `Create` returns it. For most engines the two are the same. Redis's
ref is a database number its Admin picks, and DynamoDB Local's is an
access key. Rewrites and the env file use refs.

## How an Admin reaches the server

A `Server` carries the store's `Config`, the client `Port` (the service's,
which may not be the engine's default) and the server's `Env` as the
compose file sets it. It gives you two ways in:

- **`Exec`** runs a command inside the server's container, on whichever
  machine runs it. Prefer this when the image ships its own tool (`mysql`,
  `mongosh`, `valkey-cli`, `clickhouse-client`, `rpk`). It needs no driver
  and no credentials beyond what the container has. Output is capped at
  64 KiB, so copy data with commands that keep it inside the container (a
  dump to a temp file, then a restore), never through displacer.
- **`Dial`** connects to one of the container's ports through displacer's
  own links. Use it with a Go client when the image has no shell or tool
  (Garage, NATS). Pick a client library that is popular and maintained,
  and say why in your pull request: every dependency ships in the binary.

## Rules

1. **Every method is safe to repeat.** `Create` on a store that exists
   changes nothing and returns its ref with `Created` false. `Drop` on one
   that's gone succeeds.
2. **A copy never disturbs the base.** The base's app is connected and
   working while you copy. Read a consistent view (a dump, a snapshot,
   `COPY`) and never lock, pause or disconnect its clients.
3. **Names are the engine's own.** Use `datastore.Joined` and
   `datastore.OwnsJoined` unless the engine forbids `__`. Fit the engine's
   length limit and character set, and never collide two instances.
4. **Never touch the server's own stores.** `List` leaves out system
   databases (`mysql`, `admin`, `_schemas`…), and `Owns` never claims them.
5. **If the engine can't copy, say so.** Leave copy out of `Info.Modes`
   and only `fresh` and `shared` are offered. That beats a copy that is
   slow or loses data. A broker's fresh store may hold the base's layout
   (its topics or streams), never its messages.
6. **`Wait` never trusts a setup server.** Many images run a throwaway
   server for first-run setup, then restart. `Wait` must not return nil
   for it: connect over TCP when the setup server only listens on a
   socket, or check the server's own command line. A server that can
   never work (in memory, say) gets an error wrapping
   `datastore.ErrUnsuitable` that says what to change.
7. **No new state.** Docker holds the state. If you need to remember
   something, put it on the server: a marker key, a bucket tag.

## Testing

Every engine passes the conformance suite in `datastoretest` against its real
image:

```go
func TestEngine_Conformance(t *testing.T) {
	t.Parallel()
	datastoretest.Run(t, datastoretest.Case{
		Engine: Engine{},
		Image:  "mysql:8.4",
		Env:    []string{"MYSQL_DATABASE=app", "MYSQL_ROOT_PASSWORD=pw"},
		Port:   3306,
		Rewrites: []datastoretest.Rewrite{
			{In: "mysql://root:pw@db:3306/app", Want: "mysql://root:pw@db:3306/app__feat_x"},
		},
		Seed: func(ctx context.Context, s datastore.Server, ref string) error { … },
		Seen: func(ctx context.Context, s datastore.Server, ref string) (bool, error) { … },
	})
}
```

A case can also give a client's environment (`ClientEnv`), more ports
to publish (`Ports`), files to put in the container before it starts
(`Files`), and the worktree ref its rewrites expect (`RewriteTo`).

`Seed` puts something in a store, creating the base if the server makes
none at start, and `Seen` finds it. Both take a ref. With those two the
suite checks:

- names: valid, stable, unique, owned
- rewrites
- fresh stores are empty
- copies carry the data
- dropping a copy leaves the base alone
- prune picks exactly the orphans
- every call is safe to repeat

`make test` runs only the checks that need no server.
`make datastore-test` starts each image in Docker and runs the whole suite.
Run that before you open a pull request. Postgres
(`postgres/postgres_test.go`) is the reference.

## Checklist

- [ ] `internal/datastore/<engine>/<engine>.go` with doc comments
- [ ] `<engine>_test.go` with the conformance case, plus table tests for
      names and rewrites
- [ ] one line in `engines/engines.go`
- [ ] `make datastore-test` passes
- [ ] a row in the engines table in `site/src/content/docs/worktrees.md`
