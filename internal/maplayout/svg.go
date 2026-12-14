package maplayout

import (
	"fmt"
	"html"
	"strings"
)

// DebugSVG draws a Result plainly, for tests and for eyes: territories,
// their label edges, slots, bands, the hub, routes and tiles. pxPerUnit
// sizes the image. It is not the product's drawing.
// Trails, if given, are drawn as their canvas cells.
func DebugSVG(r Result, pxPerUnit float64, trails ...Trail) []byte {
	var b strings.Builder
	pad := 0.6
	min, max := r.Bounds.Min.Sub(Point{pad, pad}), r.Bounds.Max.Add(Point{pad, pad})
	w, h := max[0]-min[0], max[1]-min[1]
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="%s %s %s %s" width="%.0f" height="%.0f" font-family="Menlo, monospace">`+"\n",
		f(min[0]), f(min[1]), f(w), f(h), w*pxPerUnit, h*pxPerUnit)
	fmt.Fprintf(&b, `<rect x="%s" y="%s" width="%s" height="%s" fill="#131413"/>`+"\n", f(min[0]), f(min[1]), f(w), f(h))
	for _, hs := range r.Hosts {
		stroke := "#757675"
		if !hs.Online {
			stroke = "#e06060"
		}
		fmt.Fprintf(&b, `<path d="%s" fill="#1a1b1a" stroke="%s" stroke-width="0.02"/>`+"\n", closed(hs.Polygon), stroke)
		a, c := hs.Polygon[hs.LabelEdge], hs.Polygon[(hs.LabelEdge+1)%6]
		fmt.Fprintf(&b, `<path d="M%s %sL%s %s" stroke="#ffa663" stroke-width="0.035" opacity="0.6"/>`+"\n", f(a[0]), f(a[1]), f(c[0]), f(c[1]))
		fmt.Fprintf(&b, `<text x="%s" y="%s" font-size="0.2" fill="#edefee">%s <tspan fill="#bcbdbc" font-size="0.15">%s</tspan></text>`+"\n",
			f(hs.Label[0]), f(hs.Label[1]-0.12), html.EscapeString(hs.Name), html.EscapeString(string(hs.Kind)))
		for _, sl := range hs.Slots {
			if sl.Container == "" {
				fmt.Fprintf(&b, `<path d="%s" fill="none" stroke="#707271" stroke-width="0.012" stroke-dasharray="0.03 0.03"/>`+"\n",
					closed(hexPoly(sl.Centre, r.Units.TileRadius)))
			}
		}
	}
	for _, tr := range trails {
		for _, a := range tr.Cells {
			fmt.Fprintf(&b, `<path d="%s" fill="#ffa663" fill-opacity="0.35" stroke="#ffa663" stroke-width="0.006"/>`+"\n",
				closed(cellPoly(CellCentre(a))))
		}
	}
	for _, bd := range r.Bands {
		dash := ""
		switch bd.Kind {
		case LinkP2P:
			dash = ` stroke-dasharray="0.02 0.06"`
		case LinkRelayed:
			dash = ` stroke-dasharray="0.12 0.08"`
		}
		fmt.Fprintf(&b, `<path d="%s" fill="none" stroke="#202221" stroke-width="%s" stroke-linejoin="round"/>`+"\n", open(bd.Path), f(r.Units.BandWidth))
		fmt.Fprintf(&b, `<path d="%s" fill="none" stroke="#8a8c8b" stroke-width="0.02" stroke-linejoin="round"%s/>`+"\n", open(bd.Path), dash)
		fmt.Fprintf(&b, `<text x="%s" y="%s" font-size="0.13" fill="#bcbdbc" text-anchor="middle" dominant-baseline="middle">%s</text>`+"\n",
			f(bd.Chip[0]), f(bd.Chip[1]), bd.Kind)
		for _, p := range bd.Ports {
			fmt.Fprintf(&b, `<circle cx="%s" cy="%s" r="0.04" fill="#8a8c8b"/>`+"\n", f(p.At[0]), f(p.At[1]))
		}
	}
	wt := map[string]string{}
	for _, c := range r.Containers {
		wt[c.ID] = c.Worktree
	}
	for _, rt := range r.Routes {
		fmt.Fprintf(&b, `<path d="%s" fill="none" stroke="%s" stroke-width="0.022" stroke-linejoin="round" opacity="0.9"/>`+"\n",
			open(rt.Path), hue(wt[rt.From]))
	}
	if r.Hub != nil {
		fmt.Fprintf(&b, `<path d="%s" fill="#2a2c2b" stroke="#868887" stroke-width="0.02"/>`+"\n",
			closed(silhouette(r.Hub.Centre, r.Hub.Radius, r.Units.HubLift)))
		fmt.Fprintf(&b, `<path d="%s" fill="#373938" stroke="#868887" stroke-width="0.02"/>`+"\n",
			closed(hexPoly(r.Hub.Centre.Add(Point{0, -r.Units.HubLift}), r.Hub.Radius)))
		fmt.Fprintf(&b, `<text x="%s" y="%s" font-size="0.18" fill="#ffa663" text-anchor="middle">hub</text>`+"\n",
			f(r.Hub.Centre[0]), f(r.Hub.Centre[1]-r.Units.HubLift+0.06))
	}
	for _, c := range r.Containers {
		top := c.Centre.Add(Point{0, -r.Units.TileLift})
		fmt.Fprintf(&b, `<path d="%s" fill="#0c0d0d" stroke="#868887" stroke-width="0.012"/>`+"\n",
			closed(silhouette(c.Centre, r.Units.TileRadius, r.Units.TileLift)))
		fmt.Fprintf(&b, `<path d="%s" fill="#373938" stroke="%s" stroke-width="0.02"/>`+"\n",
			closed(hexPoly(top, r.Units.TileRadius)), hue(c.Worktree))
		fmt.Fprintf(&b, `<text x="%s" y="%s" font-size="0.12" fill="#edefee" text-anchor="middle" dominant-baseline="middle">%s</text>`+"\n",
			f(top[0]), f(top[1]), html.EscapeString(c.Service))
	}
	b.WriteString("</svg>\n")
	return []byte(b.String())
}

func f(v float64) string { return fmt.Sprintf("%.3f", v) }

func open(ps []Point) string {
	var b strings.Builder
	for i, p := range ps {
		if i == 0 {
			b.WriteString("M")
		} else {
			b.WriteString("L")
		}
		b.WriteString(f(p[0]) + " " + f(p[1]))
	}
	return b.String()
}

func closed(ps []Point) string { return open(ps) + "Z" }

// hue is a worktree's colour: main is grey, others by hash.
func hue(wt string) string {
	if wt == "" || wt == "main" {
		return "#c5c7c6"
	}
	return fmt.Sprintf("hsl(%d, 65%%, 65%%)", int(hash01("hue", wt)*360))
}

// cellPoly is a pointy-top canvas cell.
func cellPoly(c Point) []Point {
	out := make([]Point, 6)
	for k := range out {
		out[k] = c.Add(polar(CellWidth/(2*cos30), float64(60*k-90)))
	}
	return out
}
