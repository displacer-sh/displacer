package controller

import (
	"context"
	"fmt"
	"sort"
	"time"

	"displacer.sh/displacer/internal/changes"
	"displacer.sh/displacer/internal/defaults"
)

// Advice is what displacer would change about where an instance's services
// run, each with its reason, so a person or a coding agent doesn't have to
// work it out from status. Like an overlay's suggestions (changes.go) it is
// worked out when asked for and applied only on request (Apply), except
// that the daemon may apply memory-pressure moves itself when the user
// turned that on (DISPLACER_AUTO_MOVE).
//
// What it advises:
//   - a worktree: fork what its branch changed (and what calls it), redeploy
//     forks whose code moved on, unfork forks nothing in the branch needs;
//   - a data store running on this machine goes to the server, unless
//     .displacer.yaml or the compose file put it here or it prefers local;
//   - a service whose .displacer.yaml entry says prefer: remote goes to the
//     server whenever it runs here;
//   - when this machine is short of memory, the biggest services that can
//     move go to the server, data stores first, until it wouldn't be.
//
// A service someone is working on (Need) is never advised away, nor is one
// the server says it can't run (capable.go).

// Advice kinds: why an item is advised.
const (
	AdviceChanged  = "changed"  // the worktree's code: fork or redeploy
	AdviceUnneeded = "unneeded" // a fork the branch doesn't need
	AdviceStore    = "store"    // a data store on this machine
	AdvicePrefer   = "prefer"   // prefer: remote
	AdvicePressure = "pressure" // this machine is short of memory
)

// Advice actions.
const (
	ActFork     = "fork"
	ActUnfork   = "unfork"
	ActRedeploy = "redeploy"
	ActPlace    = "shift"
)

// AdviceItem is one thing to change.
type AdviceItem struct {
	ID      string `json:"id"` // action:service[:node], stable while the advice holds
	Action  string `json:"action"`
	Service string `json:"service"`
	To      string `json:"to,omitempty"` // the node, for fork and place
	Kind    string `json:"kind"`
	Reason  string `json:"reason"`
}

// Pressure is this machine's load, which the daemon samples and hands to
// every controller (SetPressure).
type Pressure struct {
	MemUsed  uint64 `json:"memUsed"`
	MemTotal uint64 `json:"memTotal"`
	// Threshold is the share of MemTotal (0–1) above which moving services
	// off is advised; 0 turns pressure advice off.
	Threshold float64 `json:"threshold"`
	// Mem is each local container's memory by name (node.Runtime.ContainerMem).
	Mem map[string]uint64 `json:"-"`
	At  time.Time         `json:"at,omitzero"`
}

func (p Pressure) over() bool {
	return p.Threshold > 0 && p.MemTotal > 0 && float64(p.MemUsed) > p.Threshold*float64(p.MemTotal)
}

// SetPressure records the latest sample of this machine's load.
func (c *Controller) SetPressure(p Pressure) {
	c.mu.Lock()
	c.pressure = p
	c.mu.Unlock()
}

// Advise works out the instance's advice now.
func (c *Controller) Advise(ctx context.Context) []AdviceItem {
	var rep *changes.Report
	if c.IsOverlay() {
		if r, err := c.detectRecent(ctx); err == nil {
			rep = &r
		}
	}
	return c.advise(ctx, rep)
}

// advise is Advise from a change report (nil for a base, or when detection
// failed). c.mu must not be held.
// A stateful service is advised away only when its default was inferred,
// since a file or compose entry saying local is a decision. A `shift` isn't
// told apart, because saved placements include inferred ones, so the reason
// says how to make it a decision. What's left here, free to go and not yet
// advised, is offered to advisePressure.
func (c *Controller) advise(ctx context.Context, rep *changes.Report) []AdviceItem {
	var out []AdviceItem
	if rep != nil {
		out = append(out, c.adviseChanges(ctx, *rep)...)
	}
	refused := c.remoteRefuses(ctx) // before c.mu is held: it may ask the server
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.phase != "" || c.remote == "" {
		return out
	}
	local := c.localName()
	advised := map[string]bool{}
	for _, a := range out {
		advised[a.Service] = true
	}
	var movable []string
	for _, svc := range c.proj.SortedNames() {
		if c.placement[svc] != local || advised[svc] || !c.mayMove(svc) || refused(svc) {
			continue
		}
		s := c.proj.Services[svc]
		pref := c.defaults.Preference(svc)
		o, hasOrigin := c.origin[svc]
		undecided := hasOrigin && o.Source == defaults.FromInferred
		switch why := defaults.Stateful(s); {
		case pref == defaults.PreferRemote:
			out = append(out, c.placeItem(svc, AdvicePrefer, "its "+defaults.FileName+" entry says prefer: remote"))
			advised[svc] = true
		case why != "" && undecided:
			out = append(out, c.placeItem(svc, AdviceStore, why+" holding its data on this machine; on the server it survives the laptop sleeping and frees memory"+
				" (to keep it here, `displacer shift --save "+svc+" local` or prefer: local in "+defaults.FileName+")"))
			advised[svc] = true
		default:
			movable = append(movable, svc)
		}
	}
	return append(out, c.advisePressure(movable, advised)...)
}

// mayMove reports whether svc runs in this instance and nothing pins it to
// this machine.
// c.mu is held.
// A job goes with the service that waits on it, and an overlay's unforked
// service is the base's, so neither may move.
func (c *Controller) mayMove(svc string) bool {
	s := c.proj.Services[svc]
	if s.Follows() || s.HostNetwork() { // a host-networked one moves only when asked (hostnet.go)
		return false
	}
	if c.IsOverlay() && !c.forks[svc] {
		return false
	}
	if _, needed := c.needs[svc]; needed {
		return false
	}
	return s.Tied() == "" && c.defaults.Preference(svc) != defaults.PreferLocal && !c.teamService(svc) && c.busy[svc] == ""
}

func (c *Controller) placeItem(svc, kind, why string) AdviceItem {
	return AdviceItem{ID: ActPlace + ":" + svc + ":" + c.remote, Action: ActPlace, Service: svc, To: c.remote, Kind: kind,
		Reason: fmt.Sprintf("shift %s to %s: %s", svc, c.remote, why)}
}

// advisePressure picks, when memory is short, the movable services to send
// to the server: data stores first, then the biggest, until the machine
// would be under the threshold. c.mu is held.
// A service with no memory sample (not running, or too new) is skipped.
func (c *Controller) advisePressure(movable []string, advised map[string]bool) []AdviceItem {
	p := c.pressure
	if !p.over() {
		return nil
	}
	mem := func(svc string) uint64 { return p.Mem[c.serviceContainer(svc)] }
	sort.SliceStable(movable, func(i, j int) bool {
		si := defaults.Stateful(c.proj.Services[movable[i]]) != ""
		sj := defaults.Stateful(c.proj.Services[movable[j]]) != ""
		if si != sj {
			return si
		}
		return mem(movable[i]) > mem(movable[j])
	})
	target := uint64(p.Threshold * float64(p.MemTotal))
	used := p.MemUsed
	var out []AdviceItem
	for _, svc := range movable {
		if used <= target {
			break
		}
		m := mem(svc)
		if m == 0 {
			continue
		}
		used -= min(m, used)
		out = append(out, c.placeItem(svc, AdvicePressure, fmt.Sprintf("this machine's containers use %s of %s; it uses %s",
			gib(p.MemUsed), gib(p.MemTotal), gib(m))))
		advised[svc] = true
	}
	return out
}

// serviceContainer is svc's container name on this machine (node.Runtime's
// naming: dx_<instance>_<node>_<service>).
func (c *Controller) serviceContainer(svc string) string {
	return "dx_" + c.id + "_" + c.localName() + "_" + svc
}

func gib(b uint64) string { return fmt.Sprintf("%.1f GiB", float64(b)/(1<<30)) }

// adviseChanges is an overlay's change advice: the suggestions, plus forks
// the branch no longer needs.
// A fork advised to unfork isn't also advised to redeploy, since rebuilding
// it would be wasted.
func (c *Controller) adviseChanges(ctx context.Context, r changes.Report) []AdviceItem {
	sug := c.suggest(r)
	var out []AdviceItem
	for _, svc := range sortedKeys(sug.Fork) {
		to, err := c.defaultPlacement(ctx, svc)
		if err != nil {
			continue
		}
		out = append(out, AdviceItem{ID: ActFork + ":" + svc + ":" + to, Action: ActFork, Service: svc, To: to, Kind: AdviceChanged,
			Reason: fmt.Sprintf("fork %s on %s: %s", svc, to, sug.Fork[svc])})
	}
	wanted := c.wanted(r)
	c.mu.RLock()
	defer c.mu.RUnlock()
	keep := func(f string) bool { _, needed := c.needs[f]; return needed || wanted[f] }
	for _, svc := range sortedKeys(sug.Redeploy) {
		if !keep(svc) {
			continue
		}
		out = append(out, AdviceItem{ID: ActRedeploy + ":" + svc, Action: ActRedeploy, Service: svc, Kind: AdviceChanged,
			Reason: "redeploy " + svc + ": " + sug.Redeploy[svc]})
	}
	for _, f := range sortedKeys(c.forks) {
		if keep(f) {
			continue
		}
		out = append(out, AdviceItem{ID: ActUnfork + ":" + f, Action: ActUnfork, Service: f, Kind: AdviceUnneeded,
			Reason: "unfork " + f + ": this branch doesn't change it or anything it calls or shares a database with; the base's copy will do"})
	}
	return out
}

// wanted is every service the worktree's branch needs forked: what it
// changed or overrides, what calls those, and what shares a database with
// any of them, as suggest works it out but counting no existing fork as a
// reason by itself. A service the base lacks is always wanted, since only
// the worktree can run it.
func (c *Controller) wanted(r changes.Report) map[string]bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	w := map[string]bool{}
	for _, svc := range r.Changed() {
		w[svc] = true
	}
	for svc := range c.overrides() {
		w[svc] = true
	}
	for svc := range c.forks {
		if c.base.proj.Services[svc] == nil {
			w[svc] = true
		}
	}
	for grew := true; grew; {
		grew = false
		for _, caller := range changes.Callers(c.proj, sortedKeys(w)) {
			if !w[caller] {
				w[caller], grew = true, true
			}
		}
		for _, db := range c.proj.Databases() {
			users := c.proj.DatabaseUsers(db)
			hit := w[db]
			for _, u := range users {
				hit = hit || w[u]
			}
			if !hit {
				continue
			}
			for _, u := range append(users, db) {
				if !w[u] && c.forks[u] {
					w[u], grew = true, true
				}
			}
		}
	}
	return w
}
