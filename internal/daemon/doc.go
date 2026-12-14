// Package daemon is the per-user process on the developer's machine, and
// the client that talks to it.
//
// The daemon owns everything long-lived on the laptop: its mesh node (a
// link to each team machine and the hub, shared by every project), this
// laptop's device in its team, every running project instance with its
// controller, the event log, and the host router. The CLI, the MCP server
// and the app are thin clients of the one daemon, so they all see the same
// thing.
//
// The parts fit together like this:
//
//   - [Daemon] is the process. [New] prepares it, [Daemon.Extend] adds a
//     build's routes through an [Extension] and the [Host] it is given,
//     and [Daemon.Run] serves until its context ends.
//   - The control API is HTTP over a unix socket in the config directory.
//     [Client] calls it. The routes the app's UI uses are registered by
//     [Routes] over a [Backend], which *Daemon implements and so does the
//     demo world, so the UI can be built and tested without a daemon.
//   - [Snapshot] keeps every instance's status, read in the background,
//     so a client never waits on a node that doesn't answer.
//   - Worktree discovery gives each linked git worktree of a running base
//     its own overlay instance, and removes it when the worktree is gone.
//   - The registry (projects.json) brings instances back after a restart.
//     One whose server is out of reach waits and comes up when it links.
//   - [Attention], [LiveOf] and [ProjectsOf] are pure functions of what
//     the daemon reports, so the menu bar, the app and the demo agree.
//   - [ServiceFile], [Install] and [Uninstall] manage the login service
//     (a LaunchAgent on macOS, a systemd user unit on Linux).
package daemon
