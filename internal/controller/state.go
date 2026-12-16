package controller

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/statefile"
)

type state struct {
	Placement map[string]string `json:"placement"`           // service -> node name
	Forks     []string          `json:"forks,omitempty"`     // overlay only
	Pinned    []string          `json:"pinned,omitempty"`    // overlay only: unforked on purpose
	Built     map[string]string `json:"built,omitempty"`     // overlay only: input fingerprints
	HostPorts map[string]int    `json:"hostPorts,omitempty"` // overlay only
	Databases map[string]string `json:"databases,omitempty"` // overlay only: db service -> its database
	Away      map[string]Away   `json:"away,omitempty"`      // services that came home, and from where
	Owed      []string          `json:"owed,omitempty"`      // nodes to tidy when they answer again
	Own       []string          `json:"own,omitempty"`       // base only: team-shared services run as this person's own
	OwnBase   bool              `json:"ownBase,omitempty"`   // base only: this person's own base, not the team's
	Needs     map[string]Need   `json:"needs,omitempty"`     // services someone is working on, and how to undo
	// Leftovers are partial copies a failed move couldn't remove, by node:
	// displacer's own, so the next move there clears them, not refuses.
	Leftovers map[string][]string `json:"leftovers,omitempty"`
}

// loadState sets placements from the defaults (defaults.go), then from
// the saved state unless reset. A placement on a name this machine ran as
// before it was renamed is this machine's. One on a node that no longer
// exists (removed from the team) gives way to the default, with an event.
func (c *Controller) loadState() error {
	if err := c.startingPlacements(); err != nil {
		return err
	}
	if c.reset {
		c.noteInferred()
		return nil
	}
	var st state
	found, err := statefile.V1.Load(c.statePath(), &st)
	var tooNew *statefile.TooNewError
	if errors.As(err, &tooNew) {
		return err // a newer displacer's file: don't start over it
	}
	if err != nil || !found {
		c.noteInferred()
		return nil
	}
	for name, p := range st.Placement {
		if _, ok := c.proj.Services[name]; !ok {
			continue
		}
		n, err := c.resolve(p)
		if err != nil || n == c.placement[name] {
			continue
		}
		if !c.nodes.Known(n) {
			c.event("%s: saved placement is node %s, which is neither this machine nor a team machine; using its default, %s", name, n, c.placement[name])
			continue
		}
		c.placement[name] = n
	}
	for svc, a := range st.Away {
		if _, ok := c.proj.Services[svc]; ok && c.nodes.Known(a.From) {
			c.away[svc] = a
		}
	}
	for _, s := range st.Own {
		if _, ok := c.proj.Services[s]; ok && !c.IsOverlay() {
			c.own[s] = true
		}
	}
	c.ownBase = st.OwnBase && !c.IsOverlay()
	for svc, n := range st.Needs {
		if _, ok := c.proj.Services[svc]; ok {
			n.Was = c.renamed(n.Was)
			c.needs[svc] = n
		}
	}
	for _, n := range st.Owed {
		if c.nodes.Known(n) && c.renamed(n) == n {
			c.owed[n] = true
		}
	}
	for n, vs := range st.Leftovers {
		if c.nodes.Known(n) && len(vs) > 0 {
			c.leftovers[n] = vs
		}
	}
	if c.IsOverlay() {
		for _, f := range st.Forks {
			if _, ok := c.proj.Services[f]; ok {
				c.forks[f] = true
			}
		}
		for _, f := range st.Pinned {
			c.pinned[f] = true
		}
		for k, v := range st.Built {
			c.built[k] = v
		}
		for k, v := range st.HostPorts {
			c.hostPorts[k] = v
		}
		for k, v := range st.Databases {
			c.dbs[k] = v
		}
	}
	return nil
}

func (c *Controller) saveState() error {
	c.mu.RLock()
	st := state{Placement: c.placement, Owed: sortedKeys(c.owed), Own: sortedKeys(c.own), OwnBase: c.ownBase}
	if len(c.away) > 0 {
		st.Away = c.away
	}
	if len(c.needs) > 0 {
		st.Needs = c.needs
	}
	if len(c.leftovers) > 0 {
		st.Leftovers = c.leftovers
	}
	if c.IsOverlay() {
		st.Forks = sortedKeys(c.forks)
		st.Pinned = sortedKeys(c.pinned)
		st.Built = c.built
		st.HostPorts = c.hostPorts
		st.Databases = c.dbs
	}
	b, err := statefile.V1.Encode(st)
	c.mu.RUnlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(c.dir(), 0o755); err != nil {
		return err
	}
	return statefile.V1.SaveEncoded(c.statePath(), b, 0o644)
}

func (c *Controller) statePath() string { return filepath.Join(c.dir(), "state.json") }

// placementOf is the node svc is placed on.
func (c *Controller) placementOf(svc string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.placement[svc]
}

// resolve turns a placement as written (a node name, the aliases local
// and remote, or a role of the project's defaults) into a node name.
func (c *Controller) resolve(pl string) (string, error) {
	switch pl {
	case "", compose.PlacementLocal:
		return c.localName(), nil
	case compose.PlacementRemote:
		if c.remote == "" {
			if c.noRemote != "" {
				return "", fmt.Errorf(`placement "remote": %s`, c.noRemote)
			}
			return "", errors.New(`placement "remote" needs a team machine (or x-displacer.remote)`)
		}
		return c.remote, nil
	}
	if n := c.roleMap()[pl]; n != "" {
		return c.renamed(n), nil
	}
	return c.renamed(pl), nil
}

// renamed is n, or this machine's name when n is one this machine ran as
// before it was renamed (Deps.Former).
func (c *Controller) renamed(n string) string {
	if slices.Contains(c.former, n) {
		return c.localName()
	}
	return n
}

func (c *Controller) localName() string { return c.nodes.Local().Name() }

// nodeFor returns the node with that name.
func (c *Controller) nodeFor(name string) Node {
	if name == c.localName() {
		return c.nodes.Local()
	}
	return c.nodes.Get(name)
}
