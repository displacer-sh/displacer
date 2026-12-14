package maplayout

// Options are the layout's dimensions, in layout units (one unit is the
// slot pitch). The zero value means DefaultOptions; any field left zero
// takes its default.
type Options struct {
	// TileRadius is a container tile's circumradius; TileLift how far its
	// top face is raised (drawn up, toward -y). Routes keep clear of both.
	TileRadius float64
	TileLift   float64
	// Margin is the ground between the outer ring of slots and the
	// territory's edge (added to the ring radius for the inradius).
	Margin float64
	// HostGap is the least clear ground between two territories; HubGap
	// between a territory and the hub.
	HostGap float64
	HubGap  float64
	// HubRadius and HubLift size the hub.
	HubRadius float64
	HubLift   float64
	// BandWidth is a band's drawn width; BandClear the least ground
	// between a band's centre line and any territory (its own included,
	// but for the half-edge it leaves by).
	BandWidth float64
	BandClear float64
	// Wiggle scales the seeded noise on gutter costs that makes roads and
	// bands meander (0 turns it off: use NoWiggle, since 0 means default).
	Wiggle   float64
	NoWiggle bool
	// ChipW and ChipH size the box a band's chip (kind and latency) must
	// fit; the layout keeps that box clear of territories, labels, the hub
	// and other chips.
	ChipW float64
	ChipH float64
	// LabelW and LabelH size the host label box above its label edge.
	LabelW float64
	LabelH float64
	// LabelFar is how much bigger a label may be drawn zoomed out (it
	// holds a legible size on screen), grown up and right from its lower
	// left corner: chips keep clear of that box too.
	LabelFar float64
	// Roads adds each host's road network to its HostShape, for a client
	// that re-lays routes itself after a container moves.
	Roads bool
}

// DefaultOptions are displacer's Map proportions: a 32 px tile at 90 px pitch.
func DefaultOptions() Options {
	return Options{
		TileRadius: 0.355,
		TileLift:   0.145,
		Margin:     0.75,
		HostGap:    1.1,
		HubGap:     1.2,
		HubRadius:  0.555,
		HubLift:    0.22,
		BandWidth:  0.13,
		BandClear:  0.2,
		Wiggle:     1,
		LabelW:     1.9,
		LabelH:     0.34,
		LabelFar:   2.5,
		ChipW:      1.6,
		ChipH:      0.5,
	}
}

// withDefaults fills every zero field from DefaultOptions, then turns the
// noise off for NoWiggle.
func (o Options) withDefaults() Options {
	d := DefaultOptions()
	set := func(v *float64, def float64) {
		if *v <= 0 {
			*v = def
		}
	}
	set(&o.TileRadius, d.TileRadius)
	set(&o.TileLift, d.TileLift)
	set(&o.Margin, d.Margin)
	set(&o.HostGap, d.HostGap)
	set(&o.HubGap, d.HubGap)
	set(&o.HubRadius, d.HubRadius)
	set(&o.HubLift, d.HubLift)
	set(&o.BandWidth, d.BandWidth)
	set(&o.BandClear, d.BandClear)
	set(&o.Wiggle, d.Wiggle)
	set(&o.LabelW, d.LabelW)
	set(&o.LabelH, d.LabelH)
	set(&o.LabelFar, d.LabelFar)
	set(&o.ChipW, d.ChipW)
	set(&o.ChipH, d.ChipH)
	if o.NoWiggle {
		o.Wiggle = 0
	}
	return o
}
