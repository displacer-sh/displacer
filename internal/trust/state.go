package trust

import (
	"maps"
	"slices"
	"strings"
)

// Person is a member of a team. Identity is a lowercase email or
// "github:login", unique among current people. Role is one of the Role
// constants. Removed is set once the person is removed, and they never
// come back under the same ID.
type Person struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Identity string `json:"identity"`
	Role     string `json:"role"`
	Removed  bool   `json:"removed,omitempty"`
}

// Device is one of a person's laptops. Key signs the device's records and
// receives sealed data. TLS is the fingerprint of the TLS certificate it
// connects with. Revoked is set once it's revoked, and its key and TLS
// certificate are never used again.
type Device struct {
	ID      string    `json:"id"`
	Person  string    `json:"person"`
	Key     PublicKey `json:"key"`
	TLS     string    `json:"tls"`
	Name    string    `json:"name"`
	Revoked bool      `json:"revoked,omitempty"`
}

// Machine is an enrolled server. TLS is the fingerprint of the TLS
// certificate it connects with, and Tags are what policies and
// environments select it by.
type Machine struct {
	Name string    `json:"name"`
	Key  PublicKey `json:"key"`
	TLS  string    `json:"tls"`
	Tags []string  `json:"tags"`
	// Addr is where it listens, from machine.add's optional part: ""
	// when it was added through the hub, or by an older build.
	Addr string `json:"addr,omitempty"`
}

// Admin is an admin key and the person it belongs to.
type Admin struct {
	Person string    `json:"person"`
	Key    PublicKey `json:"key"`
}

// Env is an environment as its latest env.set record describes it. Its
// fields mean what [EnvSetBody]'s do.
type Env struct {
	Name        string   `json:"name"`
	MachineTags []string `json:"machineTags"`
	Laptops     bool     `json:"laptops"`
	Recipients  []string `json:"recipients"`
	Version     uint64   `json:"version"`
	SHA256      string   `json:"sha256"`
}

// State is what a team's log says, built by applying its records in
// order. Its zero value is an empty log; use NewState or LoadLog. It is not
// safe for concurrent use: callers that share one guard it.
//
// Lookups return copies. Person, Device, DeviceByTLS, Machine and
// MachineByTLS find only current entries (not removed or revoked); People
// and Devices list every entry, with Removed and Revoked set.
type State struct {
	team     string
	name     string
	founding string // the team record's name, which a rename leaves
	root     PublicKey
	started  bool
	seq      uint64
	hash     string
	people   map[string]Person
	devices  map[string]Device
	machines map[string]Machine
	admins   map[string]Admin     // by key ID
	control  map[string]PublicKey // by key ID
	retired  map[string]bool      // key IDs of revoked devices, removed machines and removed control keys
	// retiredTLS is the TLS fingerprints of removed machines. A revoked
	// device's stays on the device, which is kept.
	retiredTLS map[string]bool
	policy     []byte
	envs       map[string]Env
	envMax     map[string]uint64 // highest version each env name has had, kept after env.remove
	minBuild   string            // the team's minimum build, "" for none
	repos      map[string]Repo   // by lowercased full name
}

// NewState returns an empty state, ready for a team record.
func NewState() *State {
	return &State{
		people:     map[string]Person{},
		devices:    map[string]Device{},
		machines:   map[string]Machine{},
		admins:     map[string]Admin{},
		control:    map[string]PublicKey{},
		retired:    map[string]bool{},
		retiredTLS: map[string]bool{},
		envs:       map[string]Env{},
		envMax:     map[string]uint64{},
		repos:      map[string]Repo{},
	}
}

// Empty reports whether no record has been applied.
func (s *State) Empty() bool { return !s.started }

// Head is the last applied record's seq and hash; (0, "") when empty.
// Seqs start at 1, so head 0 always means an empty log.
func (s *State) Head() (seq uint64, hash string) { return s.seq, s.hash }

// Next is the seq the next record must have: 1 on an empty log.
func (s *State) Next() uint64 { return s.seq + 1 }

// Team is the team's ID, as records carry it.
func (s *State) Team() string { return s.team }

// TeamName is the team's name: the team record's, or the latest
// team.name record's.
func (s *State) TeamName() string { return s.name }

// Root is the team's root key.
func (s *State) Root() PublicKey { return s.root.clone() }

// Person finds a current (not removed) person by ID.
func (s *State) Person(id string) (Person, bool) {
	p, ok := s.people[id]
	if !ok || p.Removed {
		return Person{}, false
	}
	return p, true
}

// PersonByIdentity finds a current person by email or github:login.
func (s *State) PersonByIdentity(identity string) (Person, bool) {
	for _, p := range s.people {
		if !p.Removed && p.Identity == identity {
			return p, true
		}
	}
	return Person{}, false
}

// People lists everyone ever added, removed ones included, by ID.
func (s *State) People() []Person {
	return sortedValues(s.people, func(p Person) Person { return p }, func(p Person) string { return p.ID })
}

// Device finds a current (not revoked) device by ID.
func (s *State) Device(id string) (Device, bool) {
	d, ok := s.devices[id]
	if !ok || d.Revoked {
		return Device{}, false
	}
	return d.clone(), true
}

// DeviceByTLS finds a current device by its TLS fingerprint.
func (s *State) DeviceByTLS(fp string) (Device, bool) {
	for _, d := range s.devices {
		if !d.Revoked && d.TLS == fp {
			return d.clone(), true
		}
	}
	return Device{}, false
}

// Devices lists every device ever added, revoked ones included, by ID.
func (s *State) Devices() []Device {
	return sortedValues(s.devices, Device.clone, func(d Device) string { return d.ID })
}

// Machine finds a current machine by name. Removed machines are gone
// from the state.
func (s *State) Machine(name string) (Machine, bool) {
	m, ok := s.machines[name]
	return m.clone(), ok
}

// MachineByTLS finds a machine by its TLS fingerprint.
func (s *State) MachineByTLS(fp string) (Machine, bool) {
	for _, m := range s.machines {
		if m.TLS == fp {
			return m.clone(), true
		}
	}
	return Machine{}, false
}

// Machines lists the current machines by name.
func (s *State) Machines() []Machine {
	return sortedValues(s.machines, Machine.clone, func(m Machine) string { return m.Name })
}

// IsAdminKey reports whether the key with this ID is a current admin key.
func (s *State) IsAdminKey(id string) bool {
	_, ok := s.admins[id]
	return ok
}

// Admins lists the current admin keys by key ID.
func (s *State) Admins() []Admin {
	return sortedValues(s.admins, Admin.clone, func(a Admin) string { return a.Key.ID() })
}

// IsControlKey reports whether the key with this ID may sign certificates.
func (s *State) IsControlKey(id string) bool {
	_, ok := s.control[id]
	return ok
}

// ControlKeys lists the keys that may sign certificates, by ID.
func (s *State) ControlKeys() []PublicKey {
	return sortedValues(s.control, PublicKey.clone, PublicKey.ID)
}

// Policy is the latest policy document, unparsed; nil if none was set.
func (s *State) Policy() []byte { return slices.Clone(s.policy) }

// Env finds an environment by name.
func (s *State) Env(name string) (Env, bool) {
	e, ok := s.envs[name]
	return e.clone(), ok
}

// Envs lists the environments by name.
func (s *State) Envs() []Env {
	return sortedValues(s.envs, Env.clone, func(e Env) string { return e.Name })
}

// RecipientKey finds a key that may receive an environment's data key: a
// current device, machine or admin key. Root and control keys never may.
func (s *State) RecipientKey(id string) (PublicKey, bool) {
	for _, d := range s.devices {
		if !d.Revoked && d.Key.ID() == id {
			return d.Key.clone(), true
		}
	}
	for _, m := range s.machines {
		if m.Key.ID() == id {
			return m.Key.clone(), true
		}
	}
	if a, ok := s.admins[id]; ok {
		return a.Key.clone(), true
	}
	return PublicKey{}, false
}

// clone, on each value type, copies the slices it holds so the copy can
// be changed or returned without touching the state.
func (d Device) clone() Device   { d.Key = d.Key.clone(); return d }
func (m Machine) clone() Machine { m.Key = m.Key.clone(); m.Tags = slices.Clone(m.Tags); return m }
func (a Admin) clone() Admin     { a.Key = a.Key.clone(); return a }
func (e Env) clone() Env {
	e.MachineTags = slices.Clone(e.MachineTags)
	e.Recipients = slices.Clone(e.Recipients)
	return e
}

// sortedValues copies m's values, sorted by key(value).
func sortedValues[K comparable, V any](m map[K]V, cp func(V) V, key func(V) string) []V {
	out := make([]V, 0, len(m))
	for v := range maps.Values(m) {
		out = append(out, cp(v))
	}
	slices.SortFunc(out, func(a, b V) int { return strings.Compare(key(a), key(b)) })
	return out
}
