package maplayout

// HostKind is what a host is to the person looking at the map.
type HostKind string

// The kinds of host, in the order the map places them.
const (
	KindThisMac HostKind = "this-mac"
	KindServer  HostKind = "server"
	KindTeam    HostKind = "team"
)

// LinkKind is how two hosts reach each other.
type LinkKind string

// The kinds of link.
const (
	LinkDirect  LinkKind = "direct"
	LinkP2P     LinkKind = "p2p"
	LinkRelayed LinkKind = "relayed"
)

// Input is what the daemon knows, keyed by stable IDs. Slice order does
// not matter.
type Input struct {
	Hosts      []Host      `json:"hosts"`
	Hub        *Hub        `json:"hub,omitempty"`
	Containers []Container `json:"containers"`
	Links      []Link      `json:"links"`
	Routes     []Route     `json:"routes"`
	// Previous is the Placement an earlier Layout returned. Given, hosts
	// and containers keep their places across changes.
	Previous *Placement `json:"previous,omitempty"`
}

// Host is a machine: this Mac, a server, a team server.
type Host struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Kind   HostKind `json:"kind"`
	Online bool     `json:"online"`
}

// Hub is the team's hub; On names the host it runs on, if it is one.
// Centre lays the map out round it as a star (see isStar) whatever the
// links pull: a map of who connects to the hub, as the web app's Hub page
// draws, rather than of who talks to whom.
type Hub struct {
	ID     string `json:"id"`
	On     string `json:"on,omitempty"`
	Centre bool   `json:"centre,omitempty"`
}

// Container is one running service of one instance, e.g. "api.feat-billing".
type Container struct {
	ID       string `json:"id"`
	Host     string `json:"host"`
	Worktree string `json:"worktree"`
	Service  string `json:"service"`
}

// Link is how hosts A and B reach each other.
type Link struct {
	A         string   `json:"a"`
	B         string   `json:"b"`
	Kind      LinkKind `json:"kind"`
	LatencyMS float64  `json:"latencyMs,omitempty"`
}

// Route is traffic from one container to another (client to server).
type Route struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Placement is the assignment a layout made: each host's macro cell and
// lattice position, the hub's position (its Cell is -1), each container's slot. Feed it back as
// Input.Previous to keep things where they were.
type Placement struct {
	Hosts map[string]HostPlace `json:"hosts"`
	Hub   *HostPlace           `json:"hub,omitempty"`
	Slots map[string]SlotRef   `json:"slots"`
	// Relayed names the links that were relayed ("A|B"): when they
	// change, hosts and the hub are placed afresh (see relaid).
	Relayed []string `json:"relayed,omitempty"`
}

// HostPlace is where a host stands, and its size: given as Previous, a
// territory keeps at least Rings rings.
type HostPlace struct {
	Cell  int   `json:"cell"`
	At    Axial `json:"at"`
	Rings int   `json:"rings,omitempty"`
}

// SlotRef is a container's slot: an index in its host's fill order.
type SlotRef struct {
	Host  string `json:"host"`
	Index int    `json:"index"`
}
