// Package maplayout lays out displacer's Map: hosts as hexagonal territories,
// the containers on each host as tiles in slots inside its territory, the
// hub, the bands that link hosts and the routes between containers. The
// daemon runs it; the web UI and the macOS app receive the Result over the
// socket and only draw it.
//
// Layout(in, opt) is pure: no I/O, no clock, no randomness, no globals.
// The Result is in layout units (one unit is the distance between two
// neighbouring slot centres; x grows right, y grows down) for clients to
// scale.
//
// # The rules
//
// 1. Determinism. The Result is a function of the Input alone. Every list
// is sorted by stable IDs before use, every tie is broken by ID or index,
// every "organic" offset comes from an FNV-1a hash of the item's IDs, and
// coordinates are rounded to 1e-4. Permuting the Input's slices (or
// swapping a link's ends) gives byte-identical JSON.
//
// 2. Slots and territories. A host's slots are the hex rings of the slot
// lattice around its centre, filled in a fixed spiral: the centre, then
// each ring from the top, clockwise. A territory grows by whole rings, 1,
// 7, 19, 37, 61 ... slots, and is the flat-top hexagon of inradius
// rings+Margin around them. A container keeps its Previous slot index
// when given (first claim by ID wins); the others take the lowest free
// index in ID order. So adding a container never moves another, and a
// removed one leaves a hole that the next arrival takes. Given Previous,
// a territory never shrinks (a container leaving its outer ring leaves a
// hole there too), so moving a container changes only routes. Without
// Previous, assignment is by sorted ID.
//
// 3. Hosts. Hosts are ordered this Mac first, then servers, then team
// servers, each by name. They take cells of a coarse macro hex grid:
// cell 0 is the origin (the hub's, when there is one), then ring after
// ring, each ring's six corners first (top, lower right, lower left,
// upper right, bottom, upper left) and its other cells clockwise. This
// Mac takes the first free cell; then, one at a time, the host most drawn
// to those already placed (a direct or p2p link counts 2, a relayed one 1
// and a pull to the hub, a route a quarter) takes the free cell of the
// innermost ring with one that is nearest them by that weight; ties go to
// map order and to the lower cell. A cell gives a host its direction from
// the origin; the host stands at the lattice point nearest the origin,
// within 20 degrees of that ray, where it keeps HostGap from every host
// placed before it and HubGap from the hub, and its label (given air above
// and below, none beside) overlaps nothing. Hosts with a Previous place
// keep their cells, are placed first, in cell order, and stay put while
// still clear; new hosts follow. So a host never moves for one added after
// it, and growth pushes outward, never inward. Every host centre is a
// lattice point, so all slots share one lattice.
//
// 4. Labels. Each territory's top edge is its label edge: its name label
// sits above it. It is reserved: no band port, and so no route, uses it.
//
// 5. Bands. One band per pair of hosts: direct, then p2p, then relayed;
// a relayed link beside a direct or p2p one is dropped. Bands run on the
// canvas's gutters: the honeycomb the routes inside a territory run on,
// carried on across open ground. Every segment lies along one of its
// three edge directions and every turn is one of its corners: stepped,
// never curved. A band leaves a territory where a gutter crosses one of
// its edges (never the label edge), and runs on vertices that keep
// BandClear from every territory and label and off the hub. Its run is
// the cheapest on that network from any free port of one host to any of
// the other's, an edge costing its length plus a charge for running
// within a cell of another band (so bands spread). A band never runs
// along another's gutters: it may only cross one (on a honeycomb that
// shares a single edge), at a price, and shares more only if nothing
// else will do; near the hub, relayed legs may share. Relayed bands are
// laid first, then direct, then p2p, each by pair. A band's chip has
// a box ChipW by ChipH, placed on the band (else beside it, else further
// off), clear of every territory, label, the hub and the other chips.
//
// 6. The hub. It stands on a lattice point that balances its relayed
// peers: the least sum of distances to where they would stand without
// it, each weighted by its relayed links (and one more for the host it
// runs on), keeping HubGap and a little more room from every territory.
// It is placed straight after the host it is most drawn to, so the rest
// gather round it; drawn to none, after every host, so it never stands
// between hosts that link to each other; given Previous, it stays put.
// Only relayed bands touch it: each is two legs, host to hub, through
// its centre. Every leg ends at its own entry, one of the six gutter
// vertices round the hub (two to one only past six legs, and so
// on); legs keep their angular order round the hub and the assignment
// bending least wins.
//
// 7. Routes. A route between containers on one host runs through the
// gutters between its slots (every slot, empty or full, is solid; the
// gutters form a honeycomb) from one tile's edge to the other's. A route
// between hosts runs from its tile through the gutters to the port of the
// band between the two hosts, along the band in its own lane, and in from
// the far port. All routes from one host over one band follow one tree of
// gutters to the port, so they bundle into a trunk. A route between hosts
// with no band is returned Unrouted. With Options.Roads each host carries
// its gutter network (Roads), so a client can re-lay routes after a
// container moves exactly as Layout with Previous would.
//
// 8. Organic, but seeded. Gutter costs, inside territories and on the
// canvas, carry a noise seeded by an FNV hash of the route's (or trunk's,
// or band's) IDs, so among the many equally short lattice paths each
// takes its own, the same way every time. Nothing is wiggled geometrically.
//
// 9. Moves. MoveTrail gives the canvas cells a moving container's trail
// paints: from the source host's port to the destination's, along their
// band if they have one, else laid on the canvas's gutters as a band
// would be, never inside a territory and never through a label edge.
//
// 10. Scale. The same rules hold from one host to twenty and more and to
// hundreds of containers: territories grow by rings, hosts push outward,
// bands go round what they must. Problems (dangling IDs, a band with no
// clear run) are reported in Result.Problems, never panicked on.
package maplayout
