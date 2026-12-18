package controller

import (
	"context"
	"fmt"
	"slices"

	"displacer.sh/displacer/internal/wire"
)

// Leaving the team's base for one of this person's own (offline, or
// `team own`) takes a snapshot of main's data with it: each of the
// base's Postgres databases is dumped on the team's server (pg_dump in
// its container, as for a fork's copy) and restored into the person's own
// server of it, before anything that uses it starts. Only Postgres
// databases named in x-displacer.database are copied: other volumes
// (caches, uploads) start from this person's own volumes or empty, and
// the person's worktree databases on the team's server stay there.

// mainDatabases are the team base's Postgres servers this checkout has.
func (c *Controller) mainDatabases(info wire.TeamBase) []string {
	var out []string
	for svc := range info.Databases {
		if s := c.proj.Services[svc]; s != nil && s.Database != nil && s.Database.Engine == "postgres" {
			out = append(out, svc)
		}
	}
	slices.Sort(out)
	return out
}

// notCopied names the team's services whose named volumes a snapshot
// doesn't carry.
func (c *Controller) notCopied(svcs []string, copied []string) map[string][]string {
	notes := map[string][]string{}
	for _, svc := range svcs {
		s := c.proj.Services[svc]
		if s == nil || slices.Contains(copied, svc) {
			continue
		}
		for _, v := range s.Volumes {
			if !v.Bind && !v.Made.Tmpfs() {
				notes[svc] = append(notes[svc], fmt.Sprintf("%s: volume %s isn't copied from main (only Postgres databases are): yours, or empty", svc, v.Source))
				break
			}
		}
	}
	return notes
}

// dumpMain dumps main's database of each of the team base's Postgres
// servers on node on, while this project is still joined to it. A
// failure is a note, not an error: the person's own base then starts
// without main's data. cleanup removes the dump files.
func (c *Controller) dumpMain(ctx context.Context, on string, info wire.TeamBase) ([]dump, func(), map[string][]string) {
	notes := map[string][]string{}
	svcs := c.mainDatabases(info)
	if len(svcs) == 0 {
		return nil, func() {}, notes
	}
	c.event("copying main's database(s) from team %s's base on %s: %v", info.Team, on, svcs)
	dumps, cleanup, err := c.dumpAll(ctx, on, svcs, func(svc string) wire.DBStream {
		return wire.DBStream{Project: c.ident.Project, Service: svc, Database: c.proj.Services[svc].Database.Name, Main: true}
	})
	if err != nil {
		cleanup()
		c.problem("couldn't copy main's data: %v", err)
		for _, svc := range svcs {
			notes[svc] = append(notes[svc], fmt.Sprintf("%s: main's database wasn't copied (%v): your own starts from this machine's volume, or empty", svc, err))
		}
		return nil, func() {}, notes
	}
	return dumps, cleanup, notes
}

// restoreMain starts each dumped database server alone on node to and
// restores main's snapshot into it, before what uses it starts. What the
// person's own database held already is kept aside (<name>_kept_<time>).
// placeMu is held; the services are placed on to.
func (c *Controller) restoreMain(ctx context.Context, to string, dumps []dump) map[string][]string {
	notes := map[string][]string{}
	for _, d := range dumps {
		svc := d.name
		db := c.proj.Services[svc].Database
		if err := c.startAlone(ctx, svc, to); err != nil {
			notes[svc] = append(notes[svc], fmt.Sprintf("%s: main's database wasn't restored: %v", svc, err))
			continue
		}
		kept, err := c.restoreAll(ctx, to, []dump{d}, func(string) wire.DBStream {
			return wire.DBStream{Project: c.id, Service: svc, Database: db.Name, User: db.User, Password: db.Password}
		})
		notes[svc] = append(notes[svc], kept...)
		if err != nil {
			notes[svc] = append(notes[svc], fmt.Sprintf("%s: main's database wasn't restored: %v", svc, err))
			continue
		}
		notes[svc] = append(notes[svc], fmt.Sprintf("%s: a copy of main's %s (%s), taken now", svc, db.Name, HumanBytes(d.size)))
	}
	return notes
}
