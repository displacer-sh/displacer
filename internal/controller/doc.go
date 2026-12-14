// Package controller runs one instance of a compose project from the
// developer's machine: the base checkout, or an overlay for a git
// worktree. The daemon makes one [Controller] per instance and shares its
// node connections with all of them.
//
// A controller owns the instance's placements, the node each service runs
// on. It reconciles the instance's containers against them (reconcile.go):
// on every node the instance uses, each service name resolves, to the real
// container where the service runs and to a proxy everywhere else. A move
// (place.go, move.go) changes a placement and reconciles again, starting
// the new container before the old one goes, so names never stop
// resolving. A service with named volumes takes its data with it
// (volumes.go). At up, containers that already run as planned are adopted
// rather than restarted (adopt.go).
//
// An overlay runs only the services its branch changed, its forks, and
// reaches the base's containers for the rest (overlay.go, changes.go).
// Each overlay gets its own copy of the base's databases on the base's
// database server (database.go, postgres.go, prune.go).
//
// Teams add servers the controller doesn't own: a team's shared database
// servers (shared.go, own.go) and a team's base run from the main branch
// (teambase.go). When a server stops answering, the controller can bring
// its services to this machine and send them back later (home.go).
//
// Placements start from defaults: the project's .displacer.yaml, the
// compose file's x-displacer keys, and inference (defaults.go). Moves
// after that are saved in the project's .displacer directory (state.go).
// The controller also binds the instance's published ports on localhost
// (routes.go), writes an env file for tools on the host (envfile.go), and
// gives advice on what to move or fork (advice.go).
//
// [Node] is what a controller places on: [LocalNode] for this machine's
// runtime, [RemoteNode] for an agent reached over the mesh.
package controller
