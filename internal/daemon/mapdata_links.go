package daemon

import (
	"cmp"
	"slices"
	"strings"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/maplayout"
	"displacer.sh/displacer/internal/wire"
)

// platformKind is what a machine's platform says it is, for its kind on
// the map: a Kubernetes cluster or a VM; "" when it says neither.
func platformKind(p *wire.Platform) string {
	switch {
	case p == nil:
		return ""
	case p.Engine == "kubernetes":
		return "kubernetes"
	case p.VM:
		return "vm"
	}
	return ""
}

// The map's machines, how they reach each other, and which container
// calls which.

// machineSet is the person's machines: this Mac first, then each server
// by name, as the map would show them; how this Mac reaches each; the hub.
type machineSet struct {
	order  []string
	byName map[string]MapHost
	kind   map[string]maplayout.HostKind
	link   map[string]maplayout.LinkKind
	hub    *MapHub
	hubOn  string // the machine the hub runs on, if known
}

// hostKinds name a machine's host, under its name on the map.
var hostKinds = map[string]string{"apple": "Mac", "digitalocean": "droplet", "hetzner": "Hetzner", "aws": "AWS",
	"googlecloud": "Google Cloud", "raspberrypi": "Raspberry Pi", "linux": "linux", "kubernetes": "kubernetes",
	"vultr": "Vultr", "akamai": "Linode", "ovh": "OVHcloud", "scaleway": "Scaleway", "alibabacloud": "Alibaba Cloud"}

// linkKinds are an agent's Path as a band's kind.
var linkKinds = map[string]maplayout.LinkKind{"direct": maplayout.LinkDirect, "p2p": maplayout.LinkP2P,
	"relay": maplayout.LinkRelayed, "relayed": maplayout.LinkRelayed}

// mapMachines is the map's machines from what the daemon reports. A
// machine that stopped answering keeps a band to this Mac, drawn broken:
// the way it was last reached, else direct. A relayed link with no hub
// joined puts a stand-in hub on the map.
func mapMachines(src mapInputs) machineSet {
	ms := machineSet{byName: map[string]MapHost{}, kind: map[string]maplayout.HostKind{}, link: map[string]maplayout.LinkKind{}}
	local := src.in.Node
	key := src.hostOf(local, true)
	ms.order = append(ms.order, local)
	ms.byName[local] = MapHost{ID: local, Name: thisMacName, Kind: "local", Icon: "mac", Mark: key, Local: true}
	ms.kind[local] = maplayout.KindThisMac
	relayed := false
	for _, a := range src.in.Agents {
		if name, ok := strings.CutSuffix(a.Name, " (hub)"); ok {
			ms.hub = &MapHub{Name: name, Addr: a.Addr, Up: a.Connected}
			ms.hubOn = cmp.Or(src.extra.HubOn, a.On)
			continue
		}
		key := src.hostOf(a.Name, false)
		h := MapHost{ID: a.Name, Name: a.Name, Kind: hostKinds[key], Icon: "servers", Mark: key,
			Down: !a.Connected && !a.Connecting, Why: a.Why, Link: a.Path}
		if h.Kind == "" {
			h.Kind = key
		}
		if k := platformKind(a.Platform); k != "" {
			h.Kind = k
		}
		ms.kind[a.Name] = maplayout.KindServer
		if src.extra.Team[a.Name] {
			ms.kind[a.Name], h.Kind = maplayout.KindTeam, "team · "+h.Kind
		}
		if h.Down {
			h.Since = a.DownSince
		}
		if k, ok := linkKinds[a.Path]; ok && (a.Connected || h.Down) {
			ms.link[a.Name] = k
			relayed = relayed || k == maplayout.LinkRelayed
		} else if h.Down {
			ms.link[a.Name] = maplayout.LinkDirect
		}
		ms.order = append(ms.order, a.Name)
		ms.byName[a.Name] = h
	}
	if h, ok := ms.byName[ms.hubOn]; ok {
		h.Icon = "hub"
		ms.byName[ms.hubOn] = h
	}
	slices.Sort(ms.order[1:])
	if relayed && ms.hub == nil {
		ms.hub = &MapHub{Name: hubID, Up: true}
	}
	return ms
}

// pairOf is two machines' names, sorted: a link's key either way round.
func pairOf(a, b string) [2]string {
	if b < a {
		a, b = b, a
	}
	return [2]string{a, b}
}

// mapLinks are the links between the map's machines: this Mac's to each
// server, and any between two servers the MapSource knows.
func mapLinks(src mapInputs, ms machineSet, used map[string]bool) []maplayout.Link {
	var out []maplayout.Link
	local := src.in.Node
	for _, name := range ms.order[1:] {
		k, ok := ms.link[name]
		if !ok || !used[name] {
			continue
		}
		out = append(out, maplayout.Link{A: local, B: name, Kind: k, LatencyMS: src.extra.Latency[pairOf(local, name)]})
	}
	for _, l := range src.extra.Links {
		if used[l.A] && used[l.B] && l.A != l.B {
			l.LatencyMS = src.extra.Latency[pairOf(l.A, l.B)]
			out = append(out, l)
		}
	}
	return out
}

// depsOf is what a service calls: as its status says, else as the
// MapSource says.
func depsOf(svc controller.ServiceStatus, extra MapExtra) []string {
	if len(svc.DependsOn) > 0 {
		return svc.DependsOn
	}
	return extra.DependsOn[svc.Service]
}

// baseLines are main's routes: each service to what it depends on, and
// each pair the proxies saw traffic between.
func baseLines(src mapInputs, d MapDecor) [][2]string {
	var out [][2]string
	have := func(id string) bool { c, ok := d.Containers[id]; return ok && c.WT == mapMain }
	addLine := func(a, b string) {
		if a != b && have(a) && have(b) && !slices.Contains(out, [2]string{a, b}) {
			out = append(out, [2]string{a, b})
		}
	}
	for _, svc := range src.base.Services {
		for _, dep := range depsOf(svc, src.extra) {
			addLine(svc.Service, dep)
		}
	}
	for k := range src.rates {
		if k[0] != "" {
			addLine(k[0], k[1])
		}
	}
	slices.SortFunc(out, cmpPair)
	return out
}

// overlayLines are a worktree's routes: its services' calls, each end its
// own copy where it has one, else the base's.
func overlayLines(src mapInputs, ov controller.Status, forked map[string]bool, wt string, d MapDecor) [][2]string {
	resolve := func(s string) string {
		if forked[s] {
			return containerID(s, wt)
		}
		return containerID(s, mapMain)
	}
	deps := map[string][]string{}
	for _, svc := range src.base.Services {
		deps[svc.Service] = depsOf(svc, src.extra)
	}
	for _, svc := range ov.Services {
		if ds := depsOf(svc, src.extra); len(ds) > 0 {
			deps[svc.Service] = ds
		}
	}
	var out [][2]string
	for s, ds := range deps {
		for _, dep := range ds {
			a, b := resolve(s), resolve(dep)
			_, okA := d.Containers[a]
			_, okB := d.Containers[b]
			if okA && okB && a != b && !slices.Contains(out, [2]string{a, b}) {
				out = append(out, [2]string{a, b})
			}
		}
	}
	slices.SortFunc(out, cmpPair)
	return out
}

// cmpPair orders pairs by their first name, then their second.
func cmpPair(a, b [2]string) int {
	if c := strings.Compare(a[0], b[0]); c != 0 {
		return c
	}
	return strings.Compare(a[1], b[1])
}

// allRoutes is every worktree's routes once, for the layout.
func allRoutes(lines map[string][][2]string) []maplayout.Route {
	var all [][2]string
	for _, ls := range lines {
		for _, l := range ls {
			if !slices.Contains(all, l) {
				all = append(all, l)
			}
		}
	}
	slices.SortFunc(all, cmpPair)
	out := make([]maplayout.Route, 0, len(all))
	for _, l := range all {
		out = append(out, maplayout.Route{From: l[0], To: l[1]})
	}
	return out
}
