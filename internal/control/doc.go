// Package control is a team's control plane: it stores each team's signed
// record log and sealed environments, keeps an audit log of what it does
// and refuses, and issues short-lived certificates to the team's devices
// and machines.
//
// # What it can and can't do
//
// The control plane holds no key that the team's records trust for
// anything but certificates. It can't forge a record, since every record
// is signed by a root, admin or device key and checked by [trust.State]
// before it's stored. It can't read secrets, since environments arrive
// already sealed to their recipients and are only checked against the
// hash their env.set record signed. What it can do is refuse service, see
// metadata (names, tags, who's in which team) and issue certificates, and
// only for devices and machines the team's log already names, and only
// while the team's control.key record names its key.
//
// # How it runs
//
// A [Server] serves any number of teams from one [controlstore.Store]. It
// runs in one of two ways:
//
//   - Inside a laptop's daemon for a team of one. There's no listener: the
//     daemon calls it in process through [Server.Local], with the same
//     JSON round trip a tunnel would do.
//   - As a mesh node that devices and machines connect to. [Server.RPCs]
//     gives the methods to serve, open to any TLS client.
//
// Callers are known only by their TLS certificate's fingerprint, which
// [Server.InTeam] looks up in the team's [trust.State] to make a [Who].
// Nothing in a method's params says who the caller is.
//
// # Methods
//
// The Server's own methods are what a team of one needs: info, sync and
// append of records, certificates, and sealed environments. Enrollment,
// invites and the audit log's methods come from an [Extension] passed in
// [Options.Extensions]; a build without one answers them as unknown
// methods. [Client] wraps every method, extensions' included, with typed
// params and results, since the wire is the same whichever build serves
// it.
//
// # Teams and locking
//
// Each served team is a [Team] with its own lock. [Server.InTeam] holds it
// while a method reads or changes the team, so appends to one team are
// serial and each record is checked against the state it extends. A team
// whose stored log holds a record this build can't read (one a newer
// control plane stored) is served its records only, until the control
// plane is updated: no appends and no certificates.
//
// A new team is created by appending its first record, the team record at
// seq 1. Anyone may do that: team IDs are random, and the team record pins
// the root key that must sign everything after it.
package control
