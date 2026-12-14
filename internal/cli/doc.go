// Package cli is the displacer command line: the cobra command tree, the
// bootstrap every command shares, and one file per command.
//
// [Run] is the whole program for the open core build. The root command
// loads the settings once, before any command runs: the process
// environment, then the env file named by --env-file or
// DISPLACER_ENV_FILE, then the defaults (see the config package). Each
// command then starts from what that bootstrap made: the settings, an
// operator's logger on stderr, and this machine's pairing store. Commands
// print their own output to stdout. Most of them are thin clients of the
// user's one daemon, which they reach over its socket and start when it
// isn't running. A few run something long-lived in the foreground
// instead: `displacer daemon`, `displacer agent` on a server and
// `displacer hub`.
//
// # Extending the command
//
// A build can be displacer with more in it. It calls [RunWith] with an
// [Extension] instead of [Run]. The Extension adds commands to the tree
// (new ones under a help group such as [GroupTeam], or subcommands and
// flags on the open core's), routes to the daemon's socket API, and RPCs
// to the hub. Its commands reach the settings, the logger and the daemon
// through a [Host], and print the way the open core's commands do with
// [NewTable], [OrDash], [Confirm] and [ErrSilent]. [Command] builds the
// same tree RunWith runs, so a build's tests can check it.
//
// The open core never imports a build that extends it. It works the same
// with or without one, and adds nothing for teams of people on its own.
package cli
