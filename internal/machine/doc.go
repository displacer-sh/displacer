// Package machine is a server's place in its team. It holds the server's
// trust key, its copy of the team's signed log, the environments sealed to
// it, and the checks the agent's mesh and runtime ask it to make. It's the
// machine side of the contract between a laptop's daemon (a device) and
// `displacer agent` (a machine).
//
// # Joining a team
//
// A machine that isn't in a team yet makes a one-time join code and uses
// it as its mesh token. A session that proves the code is [mesh.KindEnroll]
// and may call only two methods: enroll.offer, which returns the machine's
// name, trust key, TLS fingerprint and six words, and ctl.records, which
// hands it the team's whole log. The machine takes that first log only if
// it starts at the team record, verifies, and has a machine.add naming
// this machine's own key and TLS fingerprint. Taking it pins the team and
// drops the code. From then on the machine admits no token sessions.
//
// The code can also come from a join credential that `displacer machine
// new` made on a laptop ([Options.Provision]). Its code stops working when
// it expires, and the machine takes only a log whose root key is the one
// the credential names, so whoever learns the code can't enroll the
// machine into a team of their own.
//
// A machine can instead enroll through a control plane ([Machine.Join]):
// it sends a request with a one-time code, waits for an admin to approve
// it with a signed machine.add, and takes the log from the control plane.
// A request left waiting by a restart is waited on again.
//
// # Admitting sessions
//
// Once in a team, a machine admits only team credentials ([Machine.TeamAuth]):
//
//   - A device presents its current certificate. One the log accepts is a
//     controller session whose owner is the first 12 characters of the
//     device's person's ID.
//   - Another machine presents a [MachineCred] with its name, and is a
//     peer only if the log gives that name to the TLS certificate it
//     connected with. Between machines the log is the authority.
//   - A certificate issued at a log head this machine hasn't reached yet
//     is a [mesh.KindSync] session. It may only send records and
//     envelopes, and the machine closes it once its log has caught up, so
//     the device reconnects and is admitted by its certificate.
//
// Everything else is refused, and so is everything once the log removes
// this machine. Below the team's minimum build the machine refuses every
// session except sync ones, so a lowered minimum can still reach it.
//
// # Records, envelopes and checks
//
// Records reach the machine over ctl.records from devices and from the
// control plane. The log applies them in order and skips ones it has; for
// a gap the machine asks the sender for what's missing with ctl.sync.
// Envelopes arrive over ctl.env.push, or are fetched from the control
// plane, and are kept only if they match the team's current env.set
// record for their environment and are sealed to this machine. They're
// opened in memory when a container needs them ([Machine.Secrets]).
//
// [Machine.Authorize] checks each runtime operation against the team's
// policy for the session's person and this machine's name and tags. A
// missing policy, or one that doesn't parse, refuses everything.
//
// [Machine.Run] acts on revocations once the log has them: a removed
// person's devices are disconnected and their containers, volumes and
// databases purged, a revoked device is disconnected, and a removed
// machine logs that it's out. How far it got is saved, so a restart picks
// up the rest, and a failed purge is retried.
//
// # Files
//
// Everything lives in [Options.Dir]: machine.key (the trust key),
// log.jsonl (the team's log), team.json (what the log can't say: the team
// ID, the control plane, how far Run has acted, queued purges and a
// pending enrollment) and envelopes/ (one sealed envelope per
// environment).
package machine
