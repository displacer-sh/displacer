package node

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/pgadmin"
	"displacer.sh/displacer/internal/team"
)

// purgeDatabases drops owner's role, and every database it owns, on each
// of the team's servers here they have a role on: shared servers and team
// bases' database servers. A server done is forgotten in the store; one
// that fails keeps owner's role there for the next try.
func (r *Runtime) purgeDatabases(ctx context.Context, owner string, out *Purged) error {
	if r.opts.Teams == nil {
		return nil
	}
	var errs []error
	for _, srv := range r.opts.Teams.ServersOf(owner) {
		dbs, role, err := r.purgeMember(ctx, srv, owner)
		out.Databases += dbs
		if role {
			out.Roles++
		}
		if err == nil {
			err = r.opts.Teams.DropMember(srv.Key, owner)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("team %s's %s: %w", srv.Key.Team, srv.Key.Service, err))
		}
	}
	return errors.Join(errs...)
}

// purgeMember drops owner's role on srv and the databases it owns there.
// It first stops the role logging in and ends its sessions, so none are
// left and no new ones start. It reports how many databases it dropped
// and whether the role was there.
func (r *Runtime) purgeMember(ctx context.Context, srv team.Server, owner string) (int, bool, error) {
	r.sharedMu.Lock()
	defer r.sharedMu.Unlock()
	k := srv.Key
	if err := r.ensureAwake(ctx, teamProject(k), k.Service, map[string]bool{}); err != nil {
		if errors.Is(err, engine.ErrNotFound) {
			return 0, false, errors.New("its server isn't here, so its databases stay until it runs again")
		}
		return 0, false, err
	}
	if err := r.waitPostgres(ctx, srv); err != nil {
		return 0, false, err
	}
	pg, role := r.pg(srv), MemberRole(owner)
	found, err := pg.Psql(ctx, "SELECT 1 FROM pg_roles WHERE rolname = "+pgadmin.Literal(role))
	if err != nil {
		return 0, false, err
	}
	exists := found == "1"
	if exists {
		if _, err := pg.Psql(ctx, fmt.Sprintf("ALTER ROLE %s NOLOGIN", pgadmin.Ident(role)),
			fmt.Sprintf("SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity WHERE usename = %s", pgadmin.Literal(role))); err != nil {
			return 0, exists, err
		}
	}
	list, err := pg.Psql(ctx, ownedSQL(role))
	if err != nil {
		return 0, exists, err
	}
	dropped := 0
	for _, db := range strings.Split(list, "\n") {
		if db == "" {
			continue
		}
		if err := pg.Drop(ctx, db); err != nil {
			return dropped, exists, fmt.Errorf("database %s: %w", db, err)
		}
		dropped++
	}
	if exists {
		if _, err := pg.Psql(ctx, "DROP OWNED BY "+pgadmin.Ident(role), "DROP ROLE IF EXISTS "+pgadmin.Ident(role)); err != nil {
			return dropped, exists, fmt.Errorf("role %s: %w", role, err)
		}
	}
	return dropped, exists, nil
}

// ownedSQL lists the databases role owns: a member's own, their
// worktrees' and the snapshots those were copied from.
func ownedSQL(role string) string {
	return "SELECT d.datname FROM pg_database d JOIN pg_roles r ON d.datdba = r.oid WHERE r.rolname = " +
		pgadmin.Literal(role) + " ORDER BY 1"
}
