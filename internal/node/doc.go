// Package node runs a project's services on one engine: the real service
// workloads, and proxies that stand in for services running on a peer
// node.
//
// A [Runtime] is one node's half of displacer. It keeps everything that's
// displacer's own (owners, proxies, idle sleep, limits, warming, volume
// tickets, team servers) and leaves running containers to an
// engine.Engine. Its [Runtime.Handler] answers the streams peers open over
// the tunnel: dials to a service's port, RPCs, builds, volume and database
// copies, and agent logs. A stream that arrives over a tunnel is answered
// with [Runtime.DialService] only and never forwarded again, so routing
// loops can't happen.
//
// The engine is the state. Every workload, scope and volume carries
// displacer's labels ([LabelProject], [LabelNode], [LabelService],
// [LabelRole] and more), and the runtime finds what it runs by asking the
// engine. The few files it writes hold only what the engine can't: the
// images it warmed and the images it pulled with a login.
//
// # Proxies and stand-ins
//
// A proxy holds a service's name and ports on this node while the service
// runs elsewhere. The node listens on one port per service port, and a
// stand-in workload in the project's scope forwards each connection there.
// The listener sends it on to the node where the service runs, or holds
// it while the service moves. A stand-in starts each connection with a
// line naming its secret and the caller, so the node can refuse anything
// else that reaches the listener and count traffic by caller.
//
// # Owners
//
// Several people's laptops may pair with one agent, and two of them may
// both run a project called "demo". An owned runtime (an agent's) keeps
// them apart. Each controller is an owner, named by its certificate
// (tunnel.OwnerID), and every project it names is taken as its own. The
// project "demo" of owner 1a2b3c4d5e6f is "1a2b3c4d5e6f.demo" here. That
// name is used in container, network and volume names and labels, in the
// tags of images built here, and in the proxies' books. A controller can
// neither see nor reach another owner's project, since it can't name it.
//
// Agents that connect to each other say whose project they're asking for
// (wire.Header.Owner). Agents are trusted with that, and controllers
// aren't asked. A laptop's own runtime isn't owned: everything on it is
// its user's.
//
// # Environments
//
// A service spec may name a team environment (wire.ServiceSpec.Environment).
// Its container then gets that environment's secrets (Options.Secrets),
// opened in memory as it starts.
//
// A secret fills a variable the spec leaves unset or sets empty (KEY= or
// KEY: ${KEY} in compose). A value the spec gives wins. Values go only into
// the container's environment. They never go into labels ([LabelEnv]
// holds the environment's name), logs, events, errors or anything
// displacer writes. Docker itself keeps a container's environment in its
// own config, as it does for every variable.
//
// # Jobs
//
// Jobs (wire.ServiceSpec.Job) are one-shot services: a container with no
// restart policy that [Runtime.RunService] waits on until it exits, rather
// than until it's ready, however long it runs: Options.ReadyTimeout
// doesn't bound it. Exit 0 is done. Anything else fails the start, so
// whatever waits on the job doesn't start. A finished job is left exited,
// and the sleep rules leave it alone. It isn't asleep, waking what depends
// on it doesn't run it again, and a running one isn't stopped for idling.
// A service whose compose restart policy is no or on-failure
// (wire.ServiceSpec.Restart, LabelRestart) is the same once it exits 0:
// done, never asleep, and never woken or put to sleep.
//
// # Idle sleep
//
// A service container that nothing has used for Options.IdleSleep is
// stopped, keeping its volumes and its proxies. The next stream to it
// starts it again and waits until it's ready. "Used" is what this node can
// see: a stream reaching it through DialService (from a proxy here or on
// another node, the host router or a tunnel), or bytes moving on its
// network (callers on its own project network that reach it directly).
//
// Directly connected callers may hold a quiet connection open, which no
// counter sees. So a service with ports sleeps only once no awake service
// with ports that depends on it is left on this node. A service with no
// ports, such as a worker, can't be woken by a connection. It follows its
// dependencies instead: it sleeps once all of them on this node are asleep
// and wakes when any of them wakes. A worker without dependencies here
// never sleeps. Workers don't keep their dependencies awake, or neither
// could ever sleep. Setting x-displacer.sleep to never opts a service out.
//
// # Warming
//
// A laptop asks the agents its projects could move to to pull their
// registry images ahead of time (wire.MWarmImage), so a move later finds
// them there. This covers registry images only. An image built on a laptop
// moves only when someone places its service on the agent. Pulls run one
// at a time on an agent, whichever laptop asks, so twenty laptops coming up
// at once don't saturate its link.
//
// An agent remembers what it pulled for warming (ImageCache.Book) and when
// each image was last asked for or run. It prunes those images once no
// container uses them and they're past the cache's age or size budget.
// Images it didn't pull for warming, and images any container uses, are
// never pruned, so an owner's running service keeps its image.
//
// Several owners share the queue, so it's fair rather than first come.
// Each owner warms one image at a time, a few pulls run at once, and a
// warming pull gives up after a while. One owner asking for a huge or
// endless image can delay others by one slot but can't stop them. A move
// waits on warming its images.
//
// # Private registries
//
// A pull uses the first login that fits, most specific first:
//
//  1. a team registry environment whose REGISTRY covers the image, if the
//     team's policy lets the person asking run in that environment here;
//  2. this machine's own docker config (Options.Registry): the laptop's
//     ~/.docker, or one an operator gave an agent;
//  3. none, for an anonymous pull.
//
// Docker's image store is shared by everyone on the engine. So on a shared
// agent (Options.Owned), an image pulled with a login is private. It's
// listed in Options.PrivateImages, and anyone who later wants it, even
// though it's already here, must reach it with their own login. A manifest
// HEAD with that login proves it, and a success is remembered for a few
// minutes per login scope. Without this, one person's login would pull an
// image every other owner here could run, and warming would say who had
// pulled what.
//
// # Shared servers
//
// A team's members on an agent can share one database server per project
// and service instead of each running their own. The server is the
// team's. Its container belongs to the project "team-<team>.<project>",
// which no owner can name, and it's attached to each member's project
// network under the service's name, so their services reach it as they
// would their own. A member's project is bound to it (team.Store). The
// bindings are its references, and the last unbinding stops it, keeping
// its volume. Members can't exec into it, read its logs or stop it. The
// agent holds its superuser and gives each member a role and databases of
// their own on it.
//
// A member's place on a shared Postgres server is a role of their own,
// [MemberRole], with a password the agent made and a connection limit.
// Their database is [MemberDatabase], made from the team's template
// <name>_template, which stays empty until someone seeds it. Their
// worktrees' databases, <name>__<owner>__<instance>, are copied from it.
// Each is owned by the member's role with CONNECT revoked from PUBLIC, so
// no other member's role can connect to it. Every statement runs as the
// superuser over 127.0.0.1 inside the server's container.
//
// A person opting out of the team's server, or back in, takes their
// databases with them. The controller dumps each from one server
// (wire.OpDBOut) and restores it into the other (wire.OpDBIn). On the
// team's server only the caller's own databases can be dumped or replaced,
// and a restore makes them owned by the caller's role. In the caller's own
// container, the node administers as the compose file's superuser, as
// exec does.
//
// # Team bases
//
// A team's base runs on an agent from its checkout of the repo's default
// branch, as the project team-<team>.<project>. Package teambase runs it.
// A member's project of that repo is joined to it (wire.MTeamBase). The
// member runs no base of their own here, and their project's names
// resolve to the team's containers, so their worktrees' proxies, host
// routes and other nodes' proxies reach main's services unchanged. Members
// can't exec into the team's containers, read their logs, stop them or
// move them. The base's database servers give each member a role, and
// their worktrees' databases are copies of main's database made for that
// role ([Runtime.SharedDatabase]).
//
// # Open streams and purging
//
// The runtime keeps the sessions streams arrive on, and the streams open
// on each, so it can cut off one device ([Runtime.Disconnect]) or one
// person ([Runtime.Purge]) without touching anyone else's.
//
// When someone is removed from the team, nothing of theirs stays on its
// machines. Purge closes their streams, drops their roles and databases on
// the team's servers here, stops and removes every container of theirs
// (services, proxies, forks and sleeping ones), and deletes their
// networks, volumes and the images built here for them.
package node
