package node

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"displacer.sh/displacer/internal/pgadmin"
	"displacer.sh/displacer/internal/team"
	"displacer.sh/displacer/internal/wire"
)

// DefaultSharedConnLimit is a member role's connection limit when the
// agent's options give none.
const DefaultSharedConnLimit = 20

// MemberRole is owner's role on a shared server.
func MemberRole(owner string) string { return "dx_" + owner }

// MemberDatabase is owner's own database on a shared server whose compose
// file names database.
func MemberDatabase(database, owner string) string { return pgadmin.Name(database + "__" + owner) }

// pg administers srv's container as its superuser.
func (r *Runtime) pg(srv team.Server) pgadmin.Server {
	name := r.sharedContainer(srv.Key)
	return pgadmin.Server{User: srv.User, Password: srv.Superuser, Host: "127.0.0.1",
		Exec: r.execIn(name), Stream: r.streamIn(name)}
}

// execIn runs commands in container name for pgadmin.
func (r *Runtime) execIn(name string) pgadmin.Exec {
	return func(ctx context.Context, cmd []string, env ...string) (string, error) {
		res, err := r.Engine.Exec(ctx, name, cmd, env)
		if err != nil {
			return "", err
		}
		if res.ExitCode != 0 {
			msg := strings.TrimSpace(res.Stderr)
			if msg == "" {
				msg = strings.TrimSpace(res.Stdout)
			}
			return "", fmt.Errorf("%s exited %d: %s", cmd[0], res.ExitCode, msg)
		}
		return strings.TrimSpace(res.Stdout), nil
	}
}

// streamIn streams commands' input and output in container name for pgadmin.
func (r *Runtime) streamIn(name string) pgadmin.Stream {
	return func(ctx context.Context, cmd, env []string, stdin io.Reader, stdout io.Writer) error {
		return r.Engine.ExecStream(ctx, name, cmd, env, stdin, stdout)
	}
}

// waitPostgres waits until the server takes connections over TCP: the
// postgres image's first-run setup listens only on its socket, then
// restarts.
func (r *Runtime) waitPostgres(ctx context.Context, srv team.Server) error {
	ctx, cancel := context.WithTimeout(ctx, r.opts.ReadyTimeout)
	defer cancel()
	return r.pg(srv).Wait(ctx)
}

// memberSQL makes (or updates) owner's role and closes the server's own
// databases to members.
func memberSQL(role, password string, limit int) []string {
	return []string{
		fmt.Sprintf(`DO $$ BEGIN IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = %s) THEN CREATE ROLE %s; END IF; END $$`,
			pgadmin.Literal(role), pgadmin.Ident(role)),
		fmt.Sprintf("ALTER ROLE %s WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD %s CONNECTION LIMIT %d",
			pgadmin.Ident(role), pgadmin.Literal(password), limit),
		"REVOKE CONNECT, TEMPORARY ON DATABASE postgres FROM PUBLIC",
		"REVOKE CONNECT, TEMPORARY ON DATABASE template1 FROM PUBLIC",
	}
}

// lockSQL closes database db to everyone but its owner (and superusers).
func lockSQL(db string) string {
	return fmt.Sprintf("REVOKE CONNECT, TEMPORARY ON DATABASE %s FROM PUBLIC", pgadmin.Ident(db))
}

// provisionMember gives owner their role and database on srv, made from
// the team's template, and returns both names.
func (r *Runtime) provisionMember(ctx context.Context, srv team.Server, owner string, m team.Member) (string, string, error) {
	pg := r.pg(srv)
	role, db := MemberRole(owner), MemberDatabase(srv.Database, owner)
	limit := r.opts.SharedConnLimit
	if limit <= 0 {
		limit = DefaultSharedConnLimit
	}
	if _, err := pg.Psql(ctx, memberSQL(role, m.Password, limit)...); err != nil {
		return "", "", fmt.Errorf("role %s: %w", role, err)
	}
	tmpl := pgadmin.TemplateName(srv.Database)
	if ok, err := pg.Exists(ctx, tmpl); err != nil {
		return "", "", err
	} else if !ok {
		if err := pg.Create(ctx, tmpl, srv.User, ""); err != nil {
			return "", "", fmt.Errorf("team template %s: %w", tmpl, err)
		}
		if _, err := pg.Psql(ctx, lockSQL(tmpl)); err != nil {
			return "", "", err
		}
	}
	if err := r.createLocked(ctx, pg, db, role, tmpl); err != nil {
		return "", "", fmt.Errorf("database %s: %w", db, err)
	}
	return db, role, nil
}

// createLocked creates db owned by role from tmpl, closed to PUBLIC,
// unless it exists.
func (r *Runtime) createLocked(ctx context.Context, pg pgadmin.Server, db, role, tmpl string) error {
	if ok, err := pg.Exists(ctx, db); err != nil || ok {
		return err
	}
	if err := pg.Create(ctx, db, role, tmpl); err != nil {
		return err
	}
	_, err := pg.Psql(ctx, lockSQL(db))
	return err
}

// SharedDatabase makes, drops or lists owner's worktree databases on the
// shared server their project's service is bound to. Only names that
// begin with the owner's own database and "__" are ever touched. On a team
// base's database server, a new worktree database copies main's database,
// restored as the member's role so it's theirs. Elsewhere it copies the
// member's own database.
func (r *Runtime) SharedDatabase(ctx context.Context, owner string, p wire.SharedDatabaseParams) (wire.SharedDatabase, error) {
	scoped := r.scope(owner, p.Project)
	srv, ok := r.bound(scoped, p.Service)
	if !ok {
		return wire.SharedDatabase{}, fmt.Errorf("%s isn't a shared server for this project here", p.Service)
	}
	r.sharedMu.Lock()
	defer r.sharedMu.Unlock()
	pg := r.pg(srv)
	own, role := MemberDatabase(srv.Database, owner), MemberRole(owner)
	switch p.Op {
	case wire.SharedList:
		all, err := pg.Databases(ctx)
		var mine []string
		for _, n := range all {
			if strings.HasPrefix(n, own+"__") {
				mine = append(mine, n)
			}
		}
		return wire.SharedDatabase{Databases: mine}, err
	case wire.SharedDrop:
		if !strings.HasPrefix(p.Name, own+"__") {
			return wire.SharedDatabase{}, fmt.Errorf("%s isn't one of your worktrees' databases", p.Name)
		}
		return wire.SharedDatabase{Name: p.Name}, pg.Drop(ctx, p.Name)
	case wire.SharedCreate:
		name := pgadmin.OverlayName(own, p.Instance)
		if ok, err := pg.Exists(ctx, name); err != nil || ok {
			return wire.SharedDatabase{Name: name}, err
		}
		tmpl := ""
		switch {
		case p.Mode == "fresh":
		case srv.Base:
			t, _, err := pg.SnapshotAs(ctx, srv.Database, pgadmin.TemplateName(own), role, time.Duration(p.MaxAge))
			if err != nil {
				return wire.SharedDatabase{}, err
			}
			if _, err := pg.Psql(ctx, lockSQL(t)); err != nil {
				return wire.SharedDatabase{}, err
			}
			tmpl = t
		default:
			t, _, err := pg.Snapshot(ctx, own, role, time.Duration(p.MaxAge))
			if err != nil {
				return wire.SharedDatabase{}, err
			}
			if _, err := pg.Psql(ctx, lockSQL(t)); err != nil {
				return wire.SharedDatabase{}, err
			}
			tmpl = t
		}
		if err := r.createLocked(ctx, pg, name, role, tmpl); err != nil {
			return wire.SharedDatabase{}, err
		}
		return wire.SharedDatabase{Name: name, Created: true}, nil
	}
	return wire.SharedDatabase{}, fmt.Errorf("unknown shared database op %q", p.Op)
}
