// Package device is this laptop's place in its team. The laptop's daemon
// owns one [Device]; the CLI, the MCP server and the app reach it through
// the daemon's socket.
//
// # The team model
//
// A team is a signed, append-only log of records. The first record names
// the team's root key, which its owner's device holds. Every later record
// is signed by a key the log already trusts: the root key, an admin key, or
// (for a few kinds) a device's own key. People, devices, machines, admin
// keys, control plane keys, the access policy, the oldest build the team
// accepts and the environments' recipients are all records. Every laptop
// and machine keeps a full copy of the log and verifies it, so none of
// them has to trust the control plane's word about who's in the team.
//
// The control plane stores the log, hands out short-lived certificates,
// holds the sealed environments and runs invites and enrollment. A
// [Device] signs records itself and sends them to the control plane, which
// checks them against its own copy before it appends them. When another
// device appended first, the control plane refuses, and the device catches
// up and signs once more.
//
// A device shows a machine its current certificate when it connects to it
// ([Device.Cred]). The certificate is bound to the daemon's TLS
// certificate and signed by a control plane key the log names. The
// machine checks it against its own copy of the log. Certificates aren't
// kept on disk: a device asks for a new one at start and at half its life.
//
// # A team of one
//
// A laptop that makes a team without naming a control plane runs one
// inside the daemon, with no listener ([Device.Create]). Its certificates
// last a day, so machines keep working while the laptop sleeps. Since
// nobody else can reach it, such a team adds machines directly: the
// device connects to the machine with the one-time code the machine's
// agent printed, the admin compares six words derived from the machine's
// key, and the device signs machine.add and sends the machine the log over
// that session ([Device.OfferMachine], [Device.ConfirmMachine]).
// [Device.Move] later takes that control plane to a server others can
// reach, keeping every key and record, so nothing is enrolled again.
//
// # Joining a team
//
// A device joins another team with an invite code. [Device.StartJoin]
// enrolls its key with the team's control plane and gets six words for
// the admin to compare. The request waits in join.json, so a restart
// keeps waiting. Once an admin approves it, the device fetches the log,
// checks it names this device's key and TLS certificate, and takes it as
// its team. A device in an untouched team of one leaves that team first.
//
// # Keeping machines current
//
// The device sends machines what they need without being asked:
//
//   - When a link to a machine comes up ([Device.LinkUp]): the whole log
//     in batches from the start, since the device doesn't know the
//     machine's head (the machine skips records it has), then the latest
//     envelope of every environment the machine is a recipient of.
//   - Whenever the device's own log grows: the new records, to every
//     connected machine of the team. A machine that a new record removes
//     still hears of its removal.
//   - After an environment is set: the new envelope, to its machines.
//
// A machine that sees a gap asks with ctl.sync, which the device answers
// from its log ([Device.RPCs]).
//
// # Environments
//
// An environment's values are sealed with age to its recipients: the
// machines with one of its tags, the devices of people the policy lets run
// it (when laptops may), and every admin key. The env.set record names the
// recipients and the envelope's hash, and whoever opens an envelope checks
// it against that record first. When a removal or revocation leaves an
// envelope sealed to a key that no longer counts, the device seals it again
// without that key. The values themselves aren't rotated.
//
// # Files
//
// Everything lives in one directory, <config>/team, with files of mode
// 0600 in directories of 0700: device.key, root.key (a team's owner only),
// log.jsonl, team.json (its presence means "in a team"), machines.json
// (where machines listen), join.json (a join waiting for approval),
// pending.json (machine join credentials not used yet) and, for a team of
// one, control/ with the embedded control plane's key and database.
package device
