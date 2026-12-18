// Package policy is a team's access policy. It decides whether a person may
// do something on a machine in an environment, and says why in plain words.
//
// A [Policy] has named groups of people and a list of grants. Each [Grant]
// says who may use which capabilities ([Run], [Logs], [Exec], [Ports],
// [Deploy], [Host]) on which machines in which environments. Everything no grant
// covers is denied. People write a policy as YAML and [Parse] reads it
// strictly. The team's signed records carry it as JSON, and
// [Policy.Validate] checks it however it was decoded. [Policy.Allows]
// answers a question, [Policy.Explain] gives the reason as one sentence,
// and [Policy.Environments] lists the environments a person may run in,
// which are also the ones whose secrets they can read.
//
// Selectors name who and where. In a grant's Who: role:<role>,
// group:<name>, person:<id or identity>, or * for everyone. In Machines:
// tag:<tag>, machine:<name>, or * for every machine. A group's members are
// person IDs, identities (an email or github:login, matched ignoring case)
// and other groups as group:<name>.
//
// A few rules are worth knowing:
//
//   - [Target.Env] is "" when the operation isn't about an environment,
//     such as the logs of a container started without one. A grant covers
//     that case when its Environments is empty or lists "*". A grant that
//     names environments covers only those. So "*" means every environment
//     and none, and leaving environments out means none.
//   - [Host] is about the machine, not an environment: a grant gives it on
//     its machines whatever its environments say. Nobody but owners and
//     admins has it unless a grant names it.
//   - Viewers may never exec, deploy or have host. Allows refuses them whatever the
//     policy says, and Parse rejects a grant that names role:viewer with
//     any of them, since it could only be a mistake.
//   - Owners and admins are allowed everything, policy or not.
//
// The package is pure: it parses, checks and evaluates, and does no I/O.
// policy.go holds the types, parse.go reads and checks a policy, match.go
// matches selectors, and allows.go decides and explains.
package policy
