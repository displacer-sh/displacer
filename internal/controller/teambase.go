package controller

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"displacer.sh/displacer/internal/wire"
)

// The team's base is main's copy of a project, run by a team's server
// from a checkout of the repository's default branch. When an agent this base may run on is one of its team's machines and runs the
// team's base of this project's repo, the base joins it at `up`: it runs
// none of those services itself, they are placed on that agent and counted
// as running (they're the team's, never started, stopped or moved from
// here), and the
// agent resolves this project's names there to the team's containers. So
// worktrees fork on top of main as it runs on the server, and their
// databases are copies of main's, made for this person's role.
//
// `displacer team own` opts out: the choice is this person's, kept in
// the instance's state.json and never in .displacer.yaml, as with `place
// --own`. Going offline at `up` (Deps.Home) runs the person's own base too.

// teamJoin is what joining a team's base gave this base: on node On.
type teamJoin struct {
	On   string
	Info wire.TeamBase
}

// teamService reports whether the base's service svc is the team's. c.mu is held.
func (c *Controller) teamService(svc string) bool {
	return c.team.Info.Team != "" && c.teamSvcs[svc]
}

// TeamBase is the team's base this base runs on, if it joined one.
func (c *Controller) TeamBase() (node string, info wire.TeamBase) {
	b := c
	if c.IsOverlay() {
		b = c.base
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.team.On, b.team.Info
}

// ownBaseChosen reports whether the person runs their own base rather
// than the team's (an overlay: its base's choice).
func (c *Controller) ownBaseChosen() bool {
	b := c
	if c.IsOverlay() {
		b = c.base
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.ownBase
}

// ensureTeamBase asks the agents this base may run on for the team's base
// of its repo, and joins the first that has one. Not for overlays, and not
// when this person runs their own base or the instance came up offline.
// Callers hold placeMu.
func (c *Controller) ensureTeamBase(ctx context.Context) {
	if c.IsOverlay() || c.home {
		return
	}
	c.joinTeamBase(ctx, c.teamCandidates())
}

// joinTeamBase asks nodes, in order, for the team's base, and joins the
// first that has one, reporting whether one did.
func (c *Controller) joinTeamBase(ctx context.Context, nodes []string) bool {
	c.mu.RLock()
	own := c.ownBase
	c.mu.RUnlock()
	repo := gitHubRepo(filepath.Dir(c.ident.BaseFile))
	for _, n := range nodes {
		pctx, cancel := context.WithTimeout(ctx, probeTimeout)
		err := c.nodes.Ensure(pctx, n)
		var info wire.TeamBase
		if err == nil {
			info, err = c.nodeFor(n).TeamBase(pctx, wire.TeamBaseParams{Project: c.ident.Project, Repo: repo, Leave: own})
		}
		cancel()
		switch {
		case errors.Is(err, ErrUnsupported):
			continue
		case err != nil:
			c.problem("team base: %s: %v", n, err)
			continue
		case info.Team == "":
			if info.Note != "" {
				c.event("team base on %s: %s", n, info.Note)
			}
			continue
		}
		c.joinTeam(n, info)
		return true
	}
	return false
}

// teamCandidates are the agents that might run this project's team base:
// "remote", then every other agent a service is placed on.
func (c *Controller) teamCandidates() []string {
	var out []string
	seen := map[string]bool{c.localName(): true}
	add := func(n string) {
		if n != "" && !seen[n] && c.nodes.Known(n) {
			seen[n] = true
			out = append(out, n)
		}
	}
	add(c.remote)
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, svc := range c.proj.SortedNames() {
		add(c.placement[svc])
	}
	return out
}

// joinTeam places the team's services on n as running, and uses its
// database servers as this person's shared ones.
// A team service this checkout's compose file lacks is skipped.
func (c *Controller) joinTeam(n string, info wire.TeamBase) {
	c.mu.Lock()
	c.team = teamJoin{On: n, Info: info}
	c.teamSvcs = map[string]bool{}
	for _, svc := range info.Services {
		if c.proj.Services[svc] == nil {
			continue
		}
		c.teamSvcs[svc] = true
		c.placement[svc] = n
		sl := slot(n, svc)
		c.running[sl] = true
		delete(c.applied, sl)
	}
	c.mu.Unlock()
	c.sharedMu.Lock()
	for db, sh := range info.Databases {
		c.shared[db] = sh
	}
	c.sharedMu.Unlock()
	sha := info.SHA
	if len(sha) > 7 {
		sha = sha[:7]
	}
	c.event("using team %s's base on %s (main @ %s): %s", info.Team, n, sha, strings.Join(info.Services, ", "))
	if info.Error != "" {
		c.problem("team %s's base: its last update failed: %s", info.Team, info.Error)
	}
}

// leaveTeam forgets the team's base: its services are this person's own
// again, started where they are placed.
func (c *Controller) leaveTeam() {
	c.mu.Lock()
	n := c.team.On
	for svc := range c.teamSvcs {
		delete(c.running, slot(n, svc))
	}
	dbs := c.team.Info.Databases
	c.team, c.teamSvcs = teamJoin{}, map[string]bool{}
	c.mu.Unlock()
	c.sharedMu.Lock()
	for db := range dbs {
		delete(c.shared, db)
	}
	c.sharedMu.Unlock()
}

// SetOwnBase switches this base between the team's base and the person's
// own, and saves the choice. Running, it changes over now: going own, the
// services start on the agent they are placed on, their Postgres
// databases a snapshot of main's (not with empty); going back, the
// person's own containers there go (their volumes stay).
func (c *Controller) SetOwnBase(ctx context.Context, own, empty bool) (string, error) {
	if c.IsOverlay() {
		return "", errors.New("a worktree runs on its base: run this in the base's checkout")
	}
	c.placeMu.Lock()
	defer c.placeMu.Unlock()
	c.mu.Lock()
	c.ownBase = own
	on, info := c.team.On, c.team.Info
	joined := info.Team
	up := c.phase == "" && len(c.used) > 0
	c.mu.Unlock()
	if err := c.saveState(); err != nil {
		return "", err
	}
	if !up {
		return "saved; it applies at the next `displacer up`", nil
	}
	var copied []string
	if own {
		if joined == "" {
			return "this base isn't on a team's base", nil
		}
		dumps, cleanup, notes := []dump(nil), func() {}, map[string][]string{}
		if !empty {
			dumps, cleanup, notes = c.dumpMain(ctx, on, info)
		}
		defer cleanup()
		if _, err := c.nodeFor(on).TeamBase(ctx, wire.TeamBaseParams{Project: c.ident.Project, Leave: true}); err != nil {
			return "", err
		}
		c.leaveTeam()
		merge(notes, c.restoreMain(ctx, on, dumps))
		for _, svc := range sortedKeys(notes) {
			copied = append(copied, notes[svc]...)
		}
	} else {
		c.ensureTeamBase(ctx)
		c.mu.RLock()
		joined = c.team.Info.Team
		c.mu.RUnlock()
		if joined == "" {
			return "no agent here runs a team base of this project; still your own", nil
		}
	}
	if err := c.reconcile(ctx); err != nil {
		return "", err
	}
	c.retargetOverlays(ctx)
	if own {
		msg := fmt.Sprintf("running your own base on %s; team %s's base keeps running for the others", on, joined)
		if empty {
			msg += "\nits databases start empty (--empty)"
		}
		for _, n := range copied {
			msg += "\n  " + n
		}
		return msg, nil
	}
	return fmt.Sprintf("using team %s's base; your own containers went (their volumes stay)", joined), nil
}

// errTeamPlace refuses moving one of the team's services.
func (c *Controller) errTeamPlace(svc string) error {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.IsOverlay() || !c.teamService(svc) {
		return nil
	}
	return fmt.Errorf("%s is team %s's base on %s: members can't move it. Fork it in a worktree, or run your own base (`displacer team own`)",
		svc, c.team.Info.Team, c.team.On)
}
