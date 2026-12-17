package maplayout

// Result is the map as plain geometry in layout units (one unit is the
// distance between neighbouring slot centres; y grows down). Clients scale
// it and draw it; they compute no positions of their own.
type Result struct {
	Bounds     Rect             `json:"bounds"`
	Units      Units            `json:"units"`
	Hub        *HubShape        `json:"hub,omitempty"`
	Hosts      []HostShape      `json:"hosts"`
	Containers []ContainerShape `json:"containers"`
	Bands      []Band           `json:"bands"`
	Routes     []RoutePath      `json:"routes"`
	// Dropped names links left off the map: a relayed link between hosts
	// that also have a direct or p2p one.
	Dropped   []string  `json:"dropped,omitempty"`
	Problems  []string  `json:"problems,omitempty"`
	Placement Placement `json:"placement"`
}

// Rect is an axis-aligned box.
type Rect struct {
	Min Point `json:"min"`
	Max Point `json:"max"`
}

// Units are the sizes the layout assumed, for clients to draw at.
type Units struct {
	TileRadius float64 `json:"tileRadius"`
	TileLift   float64 `json:"tileLift"`
	HubRadius  float64 `json:"hubRadius"`
	HubLift    float64 `json:"hubLift"`
	BandWidth  float64 `json:"bandWidth"`
}

// HubShape is the hub: a raised hexagon on a lattice point among its
// relayed peers.
type HubShape struct {
	ID      string     `json:"id"`
	On      string     `json:"on,omitempty"`
	At      Axial      `json:"at"`
	Centre  Point      `json:"centre"`
	Radius  float64    `json:"radius"`
	Entries []HubEntry `json:"entries"`
	// Tie runs from the hub's edge to the host it runs on, for a hover line.
	Tie []Point `json:"tie,omitempty"`
}

// HubEntry is where a host's leg meets the hub: Corner k of the gutter
// ring round it (at 60k degrees, clockwise from the right). A host has one
// leg however many relayed bands it has; Band is the first of them.
type HubEntry struct {
	Band   string `json:"band"`
	Host   string `json:"host"`
	Corner int    `json:"corner"`
	At     Point  `json:"at"`
	Normal Point  `json:"normal"`
}

// HostShape is a host's territory: a flat-top hexagon around its slots.
type HostShape struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Kind   HostKind `json:"kind"`
	Online bool     `json:"online"`
	Cell   int      `json:"cell"`
	At     Axial    `json:"at"`
	Centre Point    `json:"centre"`
	// Rings is the territory's size: rings 0..Rings, 3R(R+1)+1 slots.
	Rings int `json:"rings"`
	// Fill is the host's slot indices in the order they fill: an arrival
	// takes the first one free. A client offers only that one as a drop.
	Fill     []int   `json:"fill"`
	Inradius float64 `json:"inradius"`
	Radius   float64 `json:"radius"`
	Polygon  []Point `json:"polygon"`
	Slots    []Slot  `json:"slots"`
	// LabelEdge is the polygon edge (vertex k to k+1) the name label sits
	// on; no band or route crosses it. Label is the label's anchor: the
	// left end of that edge; the label is drawn above it, LabelBox big.
	LabelEdge int      `json:"labelEdge"`
	Label     Point    `json:"label"`
	LabelBox  [2]Point `json:"labelBox"`
	// LabelFar is the most room the label may take when drawn bigger
	// zoomed out (Options.LabelFar times LabelBox, from the same lower
	// left corner). Chips keep clear of it; a client keeps the label in it.
	LabelFar [2]Point `json:"labelFar"`
	// Roads is the host's road network, with Options.Roads.
	Roads *Roads `json:"roads,omitempty"`
}

// Slot is one place for a container.
type Slot struct {
	Index     int    `json:"index"`
	At        Axial  `json:"at"`
	Centre    Point  `json:"centre"`
	Container string `json:"container,omitempty"`
}

// ContainerShape is where a container stands.
type ContainerShape struct {
	ID       string `json:"id"`
	Host     string `json:"host"`
	Worktree string `json:"worktree"`
	Service  string `json:"service"`
	Slot     int    `json:"slot"`
	At       Axial  `json:"at"`
	Centre   Point  `json:"centre"`
}

// Band is a link between two hosts: a broad path from a port on A's
// territory to a port on B's, through the hub when relayed. Path is
// straight lines: one when nothing stands between, else as few as go
// round what does. A relayed band's Path is A's leg to the hub's centre
// and on out along B's, and bands that share a host share that leg point
// for point.
type Band struct {
	ID        string   `json:"id"`
	A         string   `json:"a"`
	B         string   `json:"b"`
	Kind      LinkKind `json:"kind"`
	LatencyMS float64  `json:"latencyMs,omitempty"`
	Path      []Point  `json:"path"`
	Ports     [2]Port  `json:"ports"`
	ViaHub    bool     `json:"viaHub"`
	// Chip is the centre of the box (ChipBox, Options.ChipW by ChipH) the
	// band's chip fits: clear of every territory, label, the hub and the
	// other chips. A client keeps the chip within it at every zoom.
	Chip    Point    `json:"chip"`
	ChipBox [2]Point `json:"chipBox"`
}

// Port is where a band meets a territory: on an edge, facing out.
type Port struct {
	Host   string `json:"host"`
	Edge   int    `json:"edge"`
	At     Point  `json:"at"`
	Normal Point  `json:"normal"`
}

// RoutePath is a route drawn: from the edge of one tile to the edge of
// the other, through the gutters, and along a band in its lane.
type RoutePath struct {
	ID       string  `json:"id"`
	From     string  `json:"from"`
	To       string  `json:"to"`
	Band     string  `json:"band,omitempty"`
	Lane     int     `json:"lane"`
	Offset   float64 `json:"offset"`
	Local    bool    `json:"local"`
	Unrouted bool    `json:"unrouted,omitempty"`
	Path     []Point `json:"path"`
	// Rest is a route between hosts as drawn while its band is at rest
	// (one hairline, no lanes): the same, but on the band's centre line.
	Rest []Point `json:"rest,omitempty"`
}
