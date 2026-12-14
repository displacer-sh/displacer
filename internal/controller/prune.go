package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Pruning drops the databases worktrees left behind on the base's servers.
// A worktree's database is dropped when the daemon sees the worktree go,
// but a worktree removed while the daemon wasn't running, or after
// `displacer down` in it, leaves its database there. So when a base comes
// up (and on `displacer sync --prune`) the daemon lists the repository's
// worktrees and drops each <name>__<instance> with no worktree left.
//
// It errs towards keeping: a worktree that exists keeps its database
// whether or not it is up, the base's database and the template are never
// touched, a name displacer couldn't have made is left alone, and if the
// worktrees can't be listed nothing is dropped.

// ErrWorktreesUnknown wraps a failure to list the worktrees; nothing was dropped.
var ErrWorktreesUnknown = errors.New("can't list the worktrees, so no database was dropped")

// PrunedDatabase is a worktree database with no worktree.
type PrunedDatabase struct {
	Service string `json:"service"` // the database server
	Name    string `json:"name"`
	Dropped bool   `json:"dropped"` // false in a dry run, or when the drop failed
}

// OrphanDatabases picks, from the databases on a server whose base
// database is base, the worktree databases of no instance in live: names
// "<base>__<suffix>" where the suffix is what OverlayDatabaseName could
// have made, other than the base's, the template and live instances' own.
// Instance names start with a letter or digit and hold no uppercase, so
// "app___x" or "app__X" isn't a worktree's database of "app". A database
// kept aside by a copy (own.go) is the person's to drop, so it's never
// picked.
func OrphanDatabases(base string, existing, live []string) []string {
	keep := map[string]bool{base: true, templateName(base): true}
	for _, inst := range live {
		keep[OverlayDatabaseName(base, inst)] = true
	}
	prefix := base + "__"
	var out []string
	for _, n := range existing {
		rest, ok := strings.CutPrefix(n, prefix)
		if !ok || rest == "" || rest[0] == '_' || keep[n] || pgSafe(rest) != rest || len(n) > pgMaxIdent || strings.Contains(rest, "_kept_") {
			continue
		}
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

// PruneDatabases drops the worktree databases on the base's servers whose
// worktree is gone. live lists the instances of the worktrees that exist;
// the base's running overlays count too. With dryRun nothing is dropped.
// c is the base.
// It holds dbMu throughout, so no overlay creates a database between
// listing the worktrees and dropping. One created before belongs to a
// worktree that existed then, and is listed unless it has gone.
func (c *Controller) PruneDatabases(ctx context.Context, live func() ([]string, error), dryRun bool) ([]PrunedDatabase, error) {
	if c.IsOverlay() {
		return nil, fmt.Errorf("%s is a worktree overlay; prune from its base %s", c.id, c.ident.Project)
	}
	c.dbMu.Lock()
	defer c.dbMu.Unlock()
	insts, err := live()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrWorktreesUnknown, err)
	}
	c.mu.RLock()
	for o := range c.overlays {
		insts = append(insts, o.ident.Instance)
	}
	dbs := c.proj.Databases()
	c.mu.RUnlock()

	var out []PrunedDatabase
	var errs []error
	for _, db := range dbs {
		a := c.admin(db, c.proj.Services[db].Database)
		list, err := a.list(ctx)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: list databases: %w", db, err))
			continue
		}
		for _, name := range OrphanDatabases(a.base(), list, insts) {
			p := PrunedDatabase{Service: db, Name: name}
			if !dryRun {
				if err := a.drop(ctx, name); err != nil {
					errs = append(errs, fmt.Errorf("%s: drop database %s: %w", db, name, err))
				} else {
					p.Dropped = true
					c.say(Event{Kind: KindDatabase, Service: db}, "%s: dropped database %s: no worktree uses it", db, name)
				}
			}
			out = append(out, p)
		}
	}
	return out, errors.Join(errs...)
}
