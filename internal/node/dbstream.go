package node

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"displacer.sh/displacer/internal/pgadmin"
	"displacer.sh/displacer/internal/team"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// dbServer is where p's database lives for owner, and the role that
// should own a database restored there. The package doc's "Shared servers"
// section says how databases move. On the team's server only owner's own
// databases are allowed.
func (r *Runtime) dbServer(owner string, p wire.DBStream) (pgadmin.Server, string, error) {
	if !p.Shared {
		scoped := r.scope(owner, p.Project)
		if srv, ok := r.bound(scoped, p.Service); ok {
			return pgadmin.Server{}, "", errShared(p.Service, srv)
		}
		name := r.containerName(scoped, p.Service, "service")
		return pgadmin.Server{User: p.User, Password: p.Password, Host: "127.0.0.1",
			Exec: r.execIn(name), Stream: r.streamIn(name)}, p.User, nil
	}
	if r.opts.Teams == nil || owner == "" {
		return pgadmin.Server{}, "", errors.New("this node keeps no teams")
	}
	k := team.Key{Team: r.opts.Teams.TeamOf(owner), Project: p.Project, Service: p.Service}
	srv, ok := r.opts.Teams.Server(k)
	if k.Team == "" || !ok {
		return pgadmin.Server{}, "", fmt.Errorf("no team server for %s here", p.Service)
	}
	own := MemberDatabase(srv.Database, owner)
	if p.Database != own && !strings.HasPrefix(p.Database, own+"__") {
		return pgadmin.Server{}, "", fmt.Errorf("%s isn't one of your databases", p.Database)
	}
	return r.pg(srv), MemberRole(owner), nil
}

// mainServer is the team base's database server for p.Service, and
// main's database on it, for a member whose project is joined to that
// base: they may have a copy of it, as each of their forks' databases is.
func (r *Runtime) mainServer(ctx context.Context, owner string, p wire.DBStream) (pgadmin.Server, string, error) {
	if r.opts.Teams == nil || owner == "" {
		return pgadmin.Server{}, "", errors.New("this node runs no team bases")
	}
	t := r.opts.Teams.TeamOf(owner)
	if t == "" {
		return pgadmin.Server{}, "", errors.New("you aren't on a team here")
	}
	b, ok := r.boundBase(r.scope(owner, p.Project), p.Service)
	if !ok || b.Team != t {
		return pgadmin.Server{}, "", fmt.Errorf("%s isn't on team %s's base here", p.Project, t)
	}
	k, ok := b.Databases[p.Service]
	if !ok {
		return pgadmin.Server{}, "", fmt.Errorf("%s isn't a database server of team %s's base", p.Service, t)
	}
	srv, ok := r.opts.Teams.Server(k)
	if !ok {
		return pgadmin.Server{}, "", fmt.Errorf("team %s's %s has no server here", t, p.Service)
	}
	return r.pg(srv), srv.Database, nil
}

// DumpDB writes p's database, for owner, to w.
func (r *Runtime) DumpDB(ctx context.Context, owner string, p wire.DBStream, w io.Writer) error {
	if p.Main {
		pg, db, err := r.mainServer(ctx, owner, p)
		if err != nil {
			return err
		}
		r.opts.Log.Info("dumping main's database for a member", "project", p.Project, "service", p.Service,
			"database", db, "owner", owner)
		return pg.Dump(ctx, db, w)
	}
	pg, _, err := r.dbServer(owner, p)
	if err != nil {
		return err
	}
	r.opts.Log.Info("dumping database", "project", p.Project, "service", p.Service, "database", p.Database, "shared", p.Shared)
	return pg.Dump(ctx, p.Database, w)
}

// RestoreDB makes p's database, for owner, a fresh one holding the dump
// in rd, keeping what was there aside. It waits for the server first,
// since one just started for the restore may still be initializing.
func (r *Runtime) RestoreDB(ctx context.Context, owner string, p wire.DBStream, rd io.Reader) (wire.DBRestored, error) {
	if p.Main {
		return wire.DBRestored{}, errors.New("main's database is the team's: nothing is restored into it")
	}
	pg, role, err := r.dbServer(owner, p)
	if err != nil {
		return wire.DBRestored{}, err
	}
	if p.Shared {
		r.sharedMu.Lock()
		defer r.sharedMu.Unlock()
	}
	wctx, cancel := context.WithTimeout(ctx, r.opts.ReadyTimeout)
	err = pg.Wait(wctx)
	cancel()
	if err != nil {
		return wire.DBRestored{}, err
	}
	r.opts.Log.Info("restoring database", "project", p.Project, "service", p.Service, "database", p.Database, "shared", p.Shared)
	kept, err := pg.Replace(ctx, p.Database, role, rd, time.Now())
	if err == nil && p.Shared {
		_, err = pg.Psql(ctx, lockSQL(p.Database))
	}
	return wire.DBRestored{Kept: kept}, err
}

// serveDB answers OpDBOut and OpDBIn. A dump's framed body is always
// ended, even after a failure, so the Response after it can say what went
// wrong.
func (r *Runtime) serveDB(ctx context.Context, owner string, h wire.Header, c net.Conn) {
	defer func() { _ = c.Close() }()
	var p wire.DBStream
	if err := json.Unmarshal(h.Params, &p); err != nil {
		tunnel.Reply(c, nil, err)
		return
	}
	if h.Op == wire.OpDBIn {
		res, err := r.RestoreDB(ctx, owner, p, wire.Unframe(c))
		tunnel.Reply(c, res, err)
		return
	}
	pr, pw := io.Pipe()
	sent := make(chan error, 1)
	go func() {
		_, err := io.Copy(c, wire.Frame(pr))
		_ = pr.CloseWithError(err)
		sent <- err
	}()
	err := r.DumpDB(ctx, owner, p, pw)
	_ = pw.Close()
	if serr := <-sent; serr != nil {
		return
	}
	tunnel.Reply(c, nil, err)
}
