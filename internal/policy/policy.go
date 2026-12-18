package policy

// The capabilities a grant can give.
const (
	// Run lets a person start containers on a machine. Running in an
	// environment hands its secrets to the containers.
	Run = "run"
	// Logs lets a person read their own containers' logs.
	Logs = "logs"
	// Exec lets a person get a shell in their own containers.
	Exec = "exec"
	// Ports lets a person reach their own containers' ports.
	Ports = "ports"
	// Deploy lets a person change the team's shared deployment of a
	// project.
	Deploy = "deploy"
	// Host lets a person run services that reach past their container
	// into the machine: privileged, host paths, the Docker socket, the
	// host's network, devices and the capabilities that amount to those.
	// It's about the machine, so a grant's environments don't limit it.
	Host = "host"
)

// The roles a person can hold in a team, from most to least able.
const (
	// Owner may do everything, whatever the policy says.
	Owner = "owner"
	// Admin may do everything, whatever the policy says.
	Admin = "admin"
	// Member may do what the policy grants.
	Member = "member"
	// Viewer may do what the policy grants, except exec and deploy.
	Viewer = "viewer"
)

// Selector prefixes, and the wildcard.
const (
	prefixRole    = "role:"
	prefixGroup   = "group:"
	prefixPerson  = "person:"
	prefixTag     = "tag:"
	prefixMachine = "machine:"
	// Any is the wildcard. In Who it means everyone, in Machines every
	// machine, and in Environments every environment and none.
	Any = "*"
)

// Capabilities lists every capability, in a fixed order.
func Capabilities() []string { return []string{Run, Logs, Exec, Ports, Deploy, Host} }

// Roles lists every role, from most to least able.
func Roles() []string { return []string{Owner, Admin, Member, Viewer} }

// Policy is a team's groups and grants. Records store it as JSON; people
// write it as YAML. Both use the same field names.
type Policy struct {
	// Groups maps a group name to its members: identities (an email,
	// github:login), person IDs, or other groups as group:<name>.
	Groups map[string][]string `json:"groups,omitempty" yaml:"groups,omitempty"`
	// Grants are checked in order. The first that covers a request allows
	// it, and Explain names it by its place in the list, counted from 1.
	Grants []Grant `json:"grants,omitempty" yaml:"grants,omitempty"`
}

// Grant lets the people in Who do what Can lists, on the machines in
// Machines, in the environments in Environments.
type Grant struct {
	// Who holds role:<role>, group:<name>, person:<id or identity>, or *.
	Who []string `json:"who" yaml:"who"`
	// Machines holds tag:<tag>, machine:<name>, or *.
	Machines []string `json:"machines" yaml:"machines"`
	// Environments holds environment names or *. Left empty, the grant
	// covers only operations outside any environment.
	Environments []string `json:"environments,omitempty" yaml:"environments,omitempty"`
	// Can holds capabilities: run, logs, exec, ports, deploy or host.
	Can []string `json:"can" yaml:"can"`
}

// Subject is who is asking.
type Subject struct {
	// Person is the person's ID in the team.
	Person string
	// Identity is what they signed in with: an email or github:login.
	Identity string
	// Role is their role in the team, such as [Member].
	Role string
}

// Target is where the operation happens.
type Target struct {
	// Machine is the machine's name.
	Machine string
	// Tags are the machine's tags.
	Tags []string
	// Env is the environment the operation is about, or "" when it's
	// about none.
	Env string
}

// Default is the policy a new team starts with. Members may run, read
// logs, exec and reach ports on every machine, in env dev or with no
// environment at all, which covers containers started without secrets.
// Owners and admins may do everything. That's always true, so it isn't
// written as a grant.
func Default() Policy {
	return Policy{Grants: []Grant{{
		Who:          []string{prefixRole + Member},
		Machines:     []string{Any},
		Environments: []string{"dev"},
		Can:          []string{Run, Logs, Exec, Ports},
	}, {
		Who:      []string{prefixRole + Member},
		Machines: []string{Any},
		Can:      []string{Run, Logs, Exec, Ports},
	}}}
}

// isCapability reports whether c is one of [Capabilities].
func isCapability(c string) bool {
	for _, k := range Capabilities() {
		if c == k {
			return true
		}
	}
	return false
}

// isRole reports whether r is one of [Roles].
func isRole(r string) bool {
	for _, k := range Roles() {
		if r == k {
			return true
		}
	}
	return false
}

// viewerForbidden reports whether a capability may never go to a viewer.
func viewerForbidden(c string) bool { return c == Exec || c == Deploy || c == Host }
