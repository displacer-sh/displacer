package controller

import (
	"context"
	"errors"
	"fmt"
	"time"

	"displacer.sh/displacer/internal/changes"
	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/defaults"
)

// An overlay suggests, it doesn't act. Changes are detected when someone
// looks (status) or asks (Sync), never in the background, so nothing
// rebuilds or reroutes under a person or coding agent mid-edit. Sync applies
// the suggestions; an explicit unfork pins a service to the base so Sync
// leaves it alone.

// Suggestions is what an overlay would change to run the worktree's code.
type Suggestions struct {
	Fork     map[string]string `json:"fork,omitempty"`     // service -> why
	Redeploy map[string]string `json:"redeploy,omitempty"` // forked service -> why
}

// GitStat is how far a worktree has moved from its base checkout:
// commits since the merge base, files changed, lines added and removed in
// tracked files, and its last commit.
type GitStat struct {
	Ahead      int       `json:"ahead"`
	Files      int       `json:"files"`
	Added      int       `json:"added"`
	Deleted    int       `json:"deleted"`
	LastCommit time.Time `json:"lastCommit,omitzero"`
	Touched    time.Time `json:"touched,omitzero"` // the last sign of work in it (changes.Stat)
}

func gitStat(s changes.Stat) *GitStat {
	return &GitStat{Ahead: s.Ahead, Files: s.Files, Added: s.Added, Deleted: s.Deleted, LastCommit: s.LastCommit, Touched: s.Touched}
}

func (s Suggestions) empty() bool { return len(s.Fork) == 0 && len(s.Redeploy) == 0 }

// SyncResult is what Sync did.
type SyncResult struct {
	Forked     []string `json:"forked,omitempty"`
	Redeployed []string `json:"redeployed,omitempty"`
	Duration   string   `json:"duration"`
	Notes      []string `json:"notes,omitempty"`
}

func (c *Controller) detect(ctx context.Context) (changes.Report, error) {
	if !c.IsOverlay() {
		return changes.Report{}, errors.New("only a worktree overlay has changes")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return changes.Detect(ctx, c.proj, c.base.proj)
}

// suggest works out the suggestions from a report: fork what changed,
// what calls it, and what shares a database with a fork (unless pinned to
// the base or marked fork: never), and redeploy forks whose code changed
// since they were built.
// Callers and database sharers are added until nothing more is, so a
// sharer's callers are forked too.
func (c *Controller) suggest(r changes.Report) Suggestions {
	c.mu.RLock()
	defer c.mu.RUnlock()
	s := Suggestions{Fork: map[string]string{}, Redeploy: map[string]string{}}
	may := func(svc string) bool {
		_, sug := s.Fork[svc]
		cs := c.proj.Services[svc] // a host-networked one forks only when asked (hostnet.go)
		return !c.forks[svc] && !c.pinned[svc] && !sug && cs.Fork != compose.ForkNever && !cs.HostNetwork()
	}
	for _, svc := range r.Changed() {
		if may(svc) {
			s.Fork[svc] = "changed: " + r.Reason(svc)
		}
	}
	for _, svc := range sortedKeys(c.overrides()) {
		if may(svc) {
			s.Fork[svc] = "this worktree's " + defaults.FileName + " places it " + c.defaults.Services[svc]
		}
	}
	for grew := true; grew; {
		grew = false
		targets := append(r.Changed(), sortedKeys(c.forks)...)
		targets = append(targets, sortedKeys(s.Fork)...)
		for _, caller := range changes.Callers(c.proj, targets) {
			if may(caller) {
				s.Fork[caller], grew = "calls a changed or forked service", true
			}
		}
		for svc, why := range c.databaseSharers(s.Fork) {
			if may(svc) {
				s.Fork[svc], grew = why, true
			}
		}
	}
	for f := range c.forks {
		if c.proj.Services[f].Build == nil {
			continue
		}
		if built, ok := c.built[f]; ok && built != r.Fingerprint(f) {
			s.Redeploy[f] = "code changed since it was built"
		}
	}
	return s
}

// Sync forks the suggested services and redeploys stale forks, in one
// change. New forks go where Fork would put them by default.
// A stale fork is marked not running, so the reconcile rebuilds and
// restarts it.
func (c *Controller) Sync(ctx context.Context) (SyncResult, error) {
	r, err := c.detect(ctx)
	if err != nil {
		return SyncResult{}, err
	}
	sug := c.suggest(r)
	if sug.empty() {
		return SyncResult{Notes: []string{"nothing to do: the overlay already runs this worktree's code"}}, nil
	}
	forks := sortedKeys(sug.Fork)
	placements := map[string]string{}
	for _, svc := range forks {
		pl, err := c.defaultPlacement(svc)
		if err == nil {
			err = c.validate(ctx, svc, pl)
		}
		if err != nil {
			return SyncResult{}, err
		}
		placements[svc] = pl
	}
	c.placeMu.Lock()
	defer c.placeMu.Unlock()
	t0 := time.Now()
	c.mu.Lock()
	for svc, pl := range placements {
		c.forks[svc], c.placement[svc] = true, pl
		delete(c.pinned, svc)
	}
	for svc := range sug.Redeploy {
		delete(c.running, slot(c.placement[svc], svc))
	}
	c.mu.Unlock()
	c.say(Event{Kind: KindSync, Outcome: OutcomeStarted}, "sync: forking %v, redeploying %v", forks, sortedKeys(sug.Redeploy))
	if err := c.reconcile(ctx); err != nil {
		c.say(Event{Kind: KindSync, Outcome: OutcomeFailed, Error: err.Error()}, "sync failed: %v", err)
		c.mu.Lock()
		for _, svc := range forks {
			delete(c.forks, svc)
		}
		c.mu.Unlock()
		if rerr := c.reconcile(ctx); rerr != nil {
			c.problem("sync: undoing the new forks: %v", rerr)
		}
		return SyncResult{}, err
	}
	c.refreshRoutes()
	c.RefreshEnv(ctx)
	res := SyncResult{Forked: forks, Redeployed: sortedKeys(sug.Redeploy),
		Duration: time.Since(t0).Round(time.Millisecond).String()}
	for _, svc := range forks {
		if len(c.proj.Services[svc].Volumes) > 0 {
			res.Notes = append(res.Notes, svc+" has volumes; the fork starts with its own empty volumes")
		}
	}
	c.say(Event{Kind: KindSync, Outcome: OutcomeDone, Duration: res.Duration}, "sync: done in %s", res.Duration)
	return res, c.saveState()
}

// databaseSharers are the unforked services that use a database the
// overlay has (or will have, with the suggested forks) of its own, so they
// would otherwise keep using the base's. c.mu is held.
func (c *Controller) databaseSharers(suggested map[string]string) map[string]string {
	out := map[string]string{}
	willFork := func(svc string) bool { _, ok := suggested[svc]; return c.forks[svc] || ok }
	for _, db := range c.proj.Databases() {
		name, _, ok := c.ownDatabase(db)
		if !ok || willFork(db) {
			continue
		}
		users := c.proj.DatabaseUsers(db)
		var forked string
		for _, u := range users {
			if willFork(u) {
				forked = u
				break
			}
		}
		if forked == "" {
			continue
		}
		for _, u := range users {
			if !willFork(u) {
				out[u] = fmt.Sprintf("shares database %s with %s", name, forked)
			}
		}
	}
	return out
}

// defaultPlacement is where a new fork of svc goes: the worktree's
// override in its .displacer.yaml if it has one (defaults.go), else the
// remote node, or
// this machine if it bind-mounts host paths or there is no remote.
func (c *Controller) defaultPlacement(svc string) (string, error) {
	s := c.proj.Services[svc]
	if s == nil {
		return "", fmt.Errorf("unknown service %q", svc)
	}
	if v, ok := c.overrides()[svc]; ok {
		return c.softResolve(svc, defaults.Suggestion{Placement: v, Source: defaults.FromFile}), nil
	}
	pl := compose.PlacementRemote
	if s.Tied() != "" || c.remote == "" {
		pl = compose.PlacementLocal
	}
	return c.resolve(pl)
}

// recordBuilt notes the fingerprint of svc's inputs as of a build that is
// about to run, so status can tell when the code moves on.
func (c *Controller) recordBuilt(ctx context.Context, svc string) func() {
	if !c.IsOverlay() || c.proj.Services[svc].Build == nil {
		return func() {}
	}
	r, err := c.detect(ctx)
	if err != nil {
		c.log.Debug("change detection", "err", err)
		return func() {}
	}
	fp := r.Fingerprint(svc)
	return func() {
		c.mu.Lock()
		c.built[svc] = fp
		c.mu.Unlock()
	}
}
