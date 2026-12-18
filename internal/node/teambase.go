package node

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"strings"

	"displacer.sh/displacer/internal/pgadmin"
	"displacer.sh/displacer/internal/team"
	"displacer.sh/displacer/internal/wire"
)

// errTeamBase refuses what members can't do to the team's base.
func errTeamBase(svc string, b team.Base) error {
	return fmt.Errorf("%s is team %s's base (main) here: members can't exec into it, read its logs, stop or move it", svc, b.Team)
}

// boundBase is the team base project's service svc resolves to, if the
// project is joined to one that has svc.
func (r *Runtime) boundBase(project, svc string) (team.Base, bool) {
	if r.opts.Teams == nil {
		return team.Base{}, false
	}
	b, ok := r.opts.Teams.BoundBase(project)
	if !ok || (svc != "" && !slices.Contains(b.Services, svc)) {
		return team.Base{}, false
	}
	return b, true
}

// TeamBaseFor answers MTeamBase for owner: joins (or leaves) their project
// to the team base of its repo, and gives them a role on its database
// servers. The package doc's "Team bases" section says what joining means.
// Anything of the owner's own base here would answer to the same names, so
// it goes, with its shared-server bindings. Its volumes stay.
func (r *Runtime) TeamBaseFor(ctx context.Context, owner string, p wire.TeamBaseParams) (wire.TeamBase, error) {
	if r.opts.Teams == nil || owner == "" {
		return wire.TeamBase{}, nil
	}
	scoped := r.scope(owner, p.Project)
	leave := func(note string) (wire.TeamBase, error) {
		if _, err := r.opts.Teams.UnbindBase(scoped); err != nil {
			return wire.TeamBase{}, err
		}
		return wire.TeamBase{Note: note}, nil
	}
	t := r.opts.Teams.TeamOf(owner)
	if t == "" {
		return leave("")
	}
	b, ok := r.opts.Teams.FindBase(t, p.Repo, p.Project)
	switch {
	case !ok:
		return leave("")
	case p.Leave:
		return leave("you run your own base")
	case b.SHA == "":
		return leave(fmt.Sprintf("team %s's base hasn't started here yet: %s", t, cmpStr(b.Error, "no checkout of main")))
	}
	out := wire.TeamBase{Team: t, Repo: b.Repo, Project: b.Project, SHA: b.SHA, Services: b.Services,
		Updated: b.Updated, Error: b.Error, Databases: map[string]wire.SharedServer{}}
	for svc, k := range b.Databases {
		srv, ok := r.opts.Teams.Server(k)
		if !ok {
			continue
		}
		m, _, err := r.opts.Teams.MemberOn(k, owner, rand.Text())
		if err != nil {
			return wire.TeamBase{}, err
		}
		role := MemberRole(owner)
		if _, err := r.pg(srv).Psql(ctx, memberSQL(role, m.Password, r.connLimit())...); err != nil {
			return wire.TeamBase{}, fmt.Errorf("team %s's %s: role %s: %w", t, svc, role, err)
		}
		out.Databases[svc] = wire.SharedServer{Team: t, Database: MemberDatabase(srv.Database, owner), User: role, Password: m.Password}
	}
	if err := r.teardownOwn(ctx, scoped); err != nil {
		return wire.TeamBase{}, err
	}
	if err := r.opts.Teams.BindBase(scoped, b); err != nil {
		return wire.TeamBase{}, err
	}
	r.opts.Log.Info("joined team base", "team", t, "project", b.ID, "owner", owner, "sha", b.SHA)
	return out, nil
}

// connLimit is a member role's connection limit on the team's servers.
func (r *Runtime) connLimit() int {
	if r.opts.SharedConnLimit > 0 {
		return r.opts.SharedConnLimit
	}
	return DefaultSharedConnLimit
}

// cmpStr is s, or def when s is empty.
func cmpStr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// teardownOwn removes the owner's own containers of a project before it
// joins the team's base. A project already joined has nothing of its own
// running.
func (r *Runtime) teardownOwn(ctx context.Context, scoped string) error {
	if _, ok := r.opts.Teams.BoundBase(scoped); ok {
		return nil
	}
	return r.Teardown(ctx, scoped)
}

// cutLast is strings.Cut at the last sep.
func cutLast(s, sep string) (string, string, bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
}

// teamBaseStatus is a status row for each team base service a joined
// project resolves to.
func (r *Runtime) teamBaseStatus(ctx context.Context, project string) []wire.ContainerState {
	b, ok := r.boundBase(project, "")
	if !ok {
		return nil
	}
	var out []wire.ContainerState
	for _, svc := range b.Services {
		cs := wire.ContainerState{Service: svc, Role: "service", State: "missing", Shared: b.Team}
		ci, err := r.Engine.Inspect(ctx, r.containerName(b.ID, svc, "service"))
		if err == nil {
			cs.State, cs.Image = string(ci.State), ci.Image
			cs.Ports = labelPorts(ci.Labels)
			cs.Status = fmt.Sprintf("team %s's base (main @ %.7s)", b.Team, b.SHA)
		}
		out = append(out, cs)
	}
	return out
}

// SharedServerEnv is a team base's Postgres server's environment, for
// package teambase, which runs the bases. It's env with the superuser, its
// password and scram authentication set by the agent, and main's database
// made at initdb.
func SharedServerEnv(env []string, user, password, database string) []string {
	out := sharedEnv(env, user, password)
	for i, kv := range out {
		if strings.HasPrefix(kv, "POSTGRES_DB=") {
			out[i] = "POSTGRES_DB=" + database
		}
	}
	return out
}

// ReadyBaseServer waits for a team base's database server and closes its
// databases to members' roles: they get copies, never main's own. A volume
// from before main named its database has none, so it makes it as initdb
// would have.
func (r *Runtime) ReadyBaseServer(ctx context.Context, srv team.Server) error {
	if err := r.waitPostgres(ctx, srv); err != nil {
		return err
	}
	pg := r.pg(srv)
	ok, err := pg.Exists(ctx, srv.Database)
	if err != nil {
		return err
	}
	if !ok {
		if _, err := pg.Psql(ctx, fmt.Sprintf("CREATE DATABASE %s OWNER %s", pgadmin.Ident(srv.Database), pgadmin.Ident(srv.User))); err != nil {
			return err
		}
	}
	_, err = pg.Psql(ctx, "REVOKE CONNECT, TEMPORARY ON DATABASE postgres FROM PUBLIC",
		"REVOKE CONNECT, TEMPORARY ON DATABASE template1 FROM PUBLIC", lockSQL(srv.Database))
	return err
}

// LabelFingerprint is a team base container's inputs, hashed: the commit's
// trees its build and binds read, and its spec. A new commit that leaves
// it unchanged leaves the container running.
const LabelFingerprint = "io.displacer.fingerprint"

// Fingerprints maps each of project's service containers here to the
// fingerprint it was started with. A container that's neither running nor
// asleep maps to "", so it's started again.
func (r *Runtime) Fingerprints(ctx context.Context, project string) (map[string]string, error) {
	cs, err := r.Engine.List(ctx, LabelProject+"="+project, LabelNode+"="+r.Name, LabelRole+"=service")
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, c := range cs {
		if c.State == "running" || asleep("service", c.State) {
			out[c.Labels[LabelService]] = c.Labels[LabelFingerprint]
		} else {
			out[c.Labels[LabelService]] = ""
		}
	}
	return out, nil
}
