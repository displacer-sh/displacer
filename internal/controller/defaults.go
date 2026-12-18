package controller

import (
	"fmt"
	"sort"
	"strings"

	"displacer.sh/displacer/internal/defaults"
)

// Where a service starts, first match wins.
//
// A base's service: its saved placement (the base's .displacer/state.json,
// written by `displacer shift`), the project's .displacer.yaml,
// x-displacer.placement in the compose file, the inference from the
// compose file (defaults.Infer).
//
// A worktree overlay runs only its forks; every other service is the
// base's and is wherever the base put it. A fork: its saved placement (the
// worktree's own state.json, written by `shift` there), the
// worktree's override, then the fork rule (remote, unless it bind-mounts
// host paths or there is no remote). A service the base lacks runs in the
// overlay: saved, override, x-displacer.placement, this machine.
//
// A worktree is its own checkout with its own .displacer.yaml, from its
// branch. Its overrides are the entries that differ from the base's file
// (or that the base's file lacks): an unchanged copy of the base's file
// overrides nothing, so forks keep going to the server. An override on a
// service the worktree hasn't forked is a fork suggestion (`sync` forks it
// there); one on a service pinned to the base is left alone.
//
// The committed files and the inference are defaults, not demands: when
// what they name can't be had here (remote with no server, an unmapped
// role, a server for a service that bind-mounts host paths) the service
// runs on this machine and an event says why, so a teammate without
// servers can still `up`. x-displacer.placement names a node and stays
// strict, as it was before the file existed.

// startingPlacements fills placement and origin from the defaults, before
// saved placements are applied.
func (c *Controller) startingPlacements() error {
	placed, origins, err := c.defaultPlacements(c.proj.SortedNames())
	if err != nil {
		return err
	}
	for svc, n := range placed {
		c.placement[svc] = n
	}
	for svc, o := range origins {
		c.origin[svc] = o
	}
	return nil
}

// defaultPlacements is where the defaults put each of names, and for a
// base's services where that came from.
// A job isn't placed here: it goes where its parent does, whatever a file
// says.
func (c *Controller) defaultPlacements(names []string) (map[string]string, map[string]origin, error) {
	placed, origins := map[string]string{}, map[string]origin{}
	inferred := defaults.Infer(c.proj, c.remote != "")
	for _, name := range names {
		s := c.proj.Services[name]
		if s.Follows() {
			continue
		}
		if c.IsOverlay() {
			if v, ok := c.overrides()[name]; ok {
				placed[name] = c.softResolve(name, defaults.Suggestion{Placement: v, Source: defaults.FromFile})
				continue
			}
			n, err := c.resolve(s.Placement)
			if err != nil {
				return nil, nil, err
			}
			placed[name] = n
			continue
		}
		sug := inferred[name]
		if c.defaults != nil {
			if v, ok := c.defaults.Services[name]; ok {
				sug = defaults.Suggestion{Placement: v, Source: defaults.FromFile, Reason: defaults.FileName}
			}
		}
		n := ""
		if sug.Source == defaults.FromCompose {
			var err error
			if n, err = c.resolve(sug.Placement); err != nil {
				return nil, nil, err
			}
		} else {
			n = c.softResolve(name, sug)
		}
		placed[name] = n
		origins[name] = origin{Suggestion: sug, node: n}
	}
	return placed, origins, nil
}

// origin is where a service's default placement came from and the node
// it resolved to.
type origin struct {
	defaults.Suggestion
	node string
}

// softResolve resolves a default from the file or the inference, falling
// back to this machine (with an event) when it can't be had here.
func (c *Controller) softResolve(svc string, sug defaults.Suggestion) string {
	local := c.localName()
	n, why := local, ""
	switch pl := sug.Placement; pl {
	case defaults.Local, "":
	case defaults.Remote:
		if n = c.remote; n == "" {
			n, why = local, c.noRemote
			if why == "" {
				why = "the team has no machine"
			}
		}
	default:
		switch {
		case c.roleMap()[pl] != "":
			n = c.roleMap()[pl]
		case c.nodes.Known(pl):
			n = pl
		default:
			why = fmt.Sprintf("role %s isn't mapped to a server here (`displacer role %s AGENT`)", pl, pl)
		}
	}
	if tied := c.proj.Services[svc].Tied(); n != local && tied != "" {
		n, why = local, "it "+tied+", which can't move"
	}
	if why != "" {
		where := defaults.FileName
		if c.IsOverlay() {
			where = "this worktree's " + defaults.FileName
		}
		if sug.Source == defaults.FromInferred {
			where = "the inference"
		}
		c.event("%s: %s says %s, but %s; running it on %s", svc, where, sug.Placement, why, local)
	}
	return n
}

// noteInferred says, when the project has no .displacer.yaml, which
// placements were inferred and how to keep them.
func (c *Controller) noteInferred() {
	if c.IsOverlay() || c.defaults != nil {
		return
	}
	var parts []string
	for _, name := range c.proj.SortedNames() {
		if o := c.origin[name]; o.Source == defaults.FromInferred && c.placement[name] == o.node {
			parts = append(parts, name+" "+o.Placement)
		}
	}
	if len(parts) == 0 {
		return
	}
	sort.Strings(parts)
	c.event("no %s: inferred %s; `displacer init` reviews them and saves the file to commit", defaults.FileName, strings.Join(parts, ", "))
}

// roleMap maps roles to node names: the user's, which a worktree shares
// with its base.
func (c *Controller) roleMap() map[string]string {
	if c.IsOverlay() {
		return c.base.roles
	}
	return c.roles
}

// overrides are an overlay's .displacer.yaml entries that differ from the
// base's file, or that the base's file lacks. A base has none.
func (c *Controller) overrides() map[string]string {
	if !c.IsOverlay() || c.defaults == nil {
		return nil
	}
	out := map[string]string{}
	for svc, v := range c.defaults.Services {
		if c.proj.Services[svc] == nil {
			continue
		}
		if b := c.base.defaults; b != nil && b.Services[svc] == v {
			continue
		}
		out[svc] = v
	}
	return out
}
