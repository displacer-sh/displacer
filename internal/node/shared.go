package node

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/policy"
	"displacer.sh/displacer/internal/team"
	"displacer.sh/displacer/internal/wire"
)

// teamProject is the project a team's shared servers for project p run
// under here: never an owner's, since those start with a 12-digit owner ID.
func teamProject(k team.Key) string { return "team-" + k.Team + "." + k.Project }

// sharedContainer is the shared server's container name.
func (r *Runtime) sharedContainer(k team.Key) string {
	return r.containerName(teamProject(k), k.Service, "service")
}

// errShared refuses what members can't do to the team's server.
func errShared(svc string, srv team.Server) error {
	return fmt.Errorf("%s is team %s's shared server here: members can't exec into it, read its logs or stop it", svc, srv.Key.Team)
}

// UseShared runs p.Spec as the team's shared server, if owner is on a team
// here and the server can be shared, and binds owner's project to it. It
// answers Team "" (with a Note when there's a reason worth saying) when
// the caller should run the service as its own. The package doc's "Shared
// servers" section says how sharing works.
//
// When the service isn't shared, or no longer is, a binding left from
// before goes, so the owner's own server can take the name. Starting the
// team's server from this spec changes the team's deployment, so it needs
// policy.Deploy. A binding to another team's server, from before the owner
// joined this one, goes. So does the owner's own server if one ran here
// before they joined, since it would answer to the same name. Its volume
// stays.
func (r *Runtime) UseShared(ctx context.Context, owner string, p wire.SharedParams) (wire.SharedServer, error) {
	if r.opts.Teams == nil || owner == "" {
		return wire.SharedServer{}, nil
	}
	scoped := r.scope(owner, p.Spec.Project)
	r.sharedMu.Lock()
	defer r.sharedMu.Unlock()
	own := func(note string) (wire.SharedServer, error) {
		if _, ok := r.opts.Teams.Bound(scoped, p.Spec.Service); ok {
			r.unbindShared(ctx, scoped, p.Spec.Service)
		}
		return wire.SharedServer{Note: note}, nil
	}
	t := r.opts.Teams.TeamOf(owner)
	switch {
	case t == "":
		return own("")
	case p.Engine != "postgres":
		return own(fmt.Sprintf("only postgres servers are shared yet, not %s", p.Engine))
	case !p.Spec.Pull:
		return own("a shared server must be a registry image, not one built from a member's checkout")
	}
	if err := r.checkPull(p.Spec.Image); err != nil {
		return wire.SharedServer{}, err
	}
	k := team.Key{Team: t, Project: p.Spec.Project, Service: p.Spec.Service}
	img, running := r.sharedImage(ctx, k)
	if running && img != p.Spec.Image {
		return own(fmt.Sprintf("team %s's %s runs %s here and this checkout asks for %s", t, k.Service, img, p.Spec.Image))
	}
	if !running {
		if err := r.allow(ctx, policy.Deploy, wire.MUseShared, p.Spec.Project, p.Spec.Service, ""); err != nil {
			return wire.SharedServer{}, err
		}
	}
	if b, ok := r.opts.Teams.Bound(scoped, k.Service); ok && b.Key != k {
		r.unbindShared(ctx, scoped, k.Service)
	}
	if err := r.removeGracefully(ctx, r.containerName(scoped, k.Service, "service")); err != nil {
		return wire.SharedServer{}, err
	}
	srv, m, err := r.opts.Teams.Bind(k, owner, scoped, p.Database, p.User)
	if err != nil {
		return wire.SharedServer{}, err
	}
	if err := r.startShared(ctx, srv, p.Spec); err != nil {
		r.unbindShared(ctx, scoped, k.Service)
		return wire.SharedServer{}, fmt.Errorf("team %s's %s: %w", t, k.Service, err)
	}
	db, role, err := r.provisionMember(ctx, srv, owner, m)
	if err != nil {
		r.unbindShared(ctx, scoped, k.Service)
		return wire.SharedServer{}, fmt.Errorf("team %s's %s: %w", t, k.Service, err)
	}
	if _, _, err := r.ensureNetwork(ctx, scoped); err != nil {
		r.unbindShared(ctx, scoped, k.Service)
		return wire.SharedServer{}, err
	}
	if err := r.Engine.Join(ctx, r.netName(scoped), r.sharedContainer(k), k.Service); err != nil {
		r.unbindShared(ctx, scoped, k.Service)
		return wire.SharedServer{}, fmt.Errorf("attach team %s's %s: %w", t, k.Service, err)
	}
	r.opts.Log.Info("shared server in use", "team", t, "project", k.Project, "service", k.Service, "owner", owner)
	return wire.SharedServer{Team: t, Database: db, User: role, Password: m.Password}, nil
}

// sharedImage is the image of k's container and whether it is running.
func (r *Runtime) sharedImage(ctx context.Context, k team.Key) (string, bool) {
	ci, err := r.Engine.Inspect(ctx, r.sharedContainer(k))
	if err != nil || !ci.Running() {
		return "", false
	}
	return ci.Image, true
}

// startShared starts the team's server from a member's spec unless it is
// running. The superuser's password is the agent's, and clients must
// authenticate with a password: whatever the compose file says about
// either is replaced. The server takes no member's environment or file
// secrets, and it may mount only its own volumes. sharedMu is held.
func (r *Runtime) startShared(ctx context.Context, srv team.Server, spec wire.ServiceSpec) error {
	if _, running := r.sharedImage(ctx, srv.Key); running {
		return nil
	}
	tp := teamProject(srv.Key)
	s := spec
	s.Project = tp
	s.Environment = ""
	s.Env = sharedEnv(spec.Env, srv.User, srv.Superuser)
	s.Secrets = nil // a member's: the agent sets the password
	s.Binds = nil
	for _, b := range spec.Binds {
		src, rest, _ := strings.Cut(b, ":")
		if !strings.HasPrefix(src, "dx_"+spec.Project+"_") {
			return fmt.Errorf("a shared server can't bind-mount %s", src)
		}
		s.Binds = append(s.Binds, "dx_"+tp+"_"+strings.TrimPrefix(src, "dx_"+spec.Project+"_")+":"+rest)
	}
	for name, o := range spec.VolumeOptions {
		if o.Outside() {
			return fmt.Errorf("a shared server can't mount volume %s with its driver or driver_opts", name)
		}
	}
	teamVolume := func(v string) string {
		return "dx_" + tp + "_" + strings.TrimPrefix(v, "dx_"+spec.Project+"_")
	}
	s.VolumeRequests = renameKeys(spec.VolumeRequests, teamVolume)
	s.VolumeOptions = renameKeys(spec.VolumeOptions, teamVolume)
	r.opts.Log.Info("starting shared server", "team", srv.Key.Team, "project", srv.Key.Project, "service", srv.Key.Service, "image", s.Image)
	if err := r.RunService(ctx, s); err != nil {
		return err
	}
	return r.waitPostgres(ctx, srv)
}

// sharedEnv is a shared Postgres server's environment: the member's, with
// the superuser, its password, the default database and the host auth
// method set by the agent.
func sharedEnv(env []string, user, password string) []string {
	set := map[string]string{
		"POSTGRES_USER":             user,
		"POSTGRES_PASSWORD":         password,
		"POSTGRES_DB":               "postgres",
		"POSTGRES_HOST_AUTH_METHOD": "scram-sha-256",
	}
	out := slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		_, ok := set[k]
		return ok || k == "POSTGRES_PASSWORD_FILE" || k == "POSTGRES_INITDB_ARGS"
	})
	for _, k := range []string{"POSTGRES_USER", "POSTGRES_PASSWORD", "POSTGRES_DB", "POSTGRES_HOST_AUTH_METHOD"} {
		out = append(out, k+"="+set[k])
	}
	return out
}

// unbindShared detaches the shared server from scoped project's network
// and drops the binding; the last binding's going stops the server (its
// volume stays). sharedMu is held.
func (r *Runtime) unbindShared(ctx context.Context, scoped, svc string) {
	srv, left, ok, err := r.opts.Teams.Unbind(scoped, svc)
	if err != nil {
		r.opts.Log.Warn("unbind shared server", "project", scoped, "service", svc, "err", err)
	}
	if !ok {
		return
	}
	name := r.sharedContainer(srv.Key)
	if err := r.Engine.Leave(ctx, r.netName(scoped), name); err != nil {
		r.opts.Log.Warn("detach shared server", "project", scoped, "service", svc, "err", err)
	}
	if left > 0 {
		return
	}
	r.opts.Log.Info("stopping shared server: no member uses it", "team", srv.Key.Team, "project", srv.Key.Project, "service", srv.Key.Service)
	if err := r.removeGracefully(ctx, name); err != nil {
		r.opts.Log.Warn("stop shared server", "team", srv.Key.Team, "err", err)
	}
	if err := r.Engine.RemoveScope(ctx, r.netName(teamProject(srv.Key))); err != nil {
		r.opts.Log.Warn("remove shared server's network", "team", srv.Key.Team, "err", err)
	}
}

// bound is the shared server a project's service is bound to, if any. For
// a project joined to a team base, that's the base's database server for
// the service.
func (r *Runtime) bound(project, svc string) (team.Server, bool) {
	if r.opts.Teams == nil {
		return team.Server{}, false
	}
	if b, ok := r.boundBase(project, svc); ok {
		if k, ok := b.Databases[svc]; ok {
			return r.opts.Teams.Server(k)
		}
		return team.Server{}, false
	}
	return r.opts.Teams.Bound(project, svc)
}

// removeShared is RemoveService for a bound service: it unbinds.
func (r *Runtime) removeShared(ctx context.Context, ref wire.Ref) bool {
	if _, ok := r.bound(ref.Project, ref.Service); !ok {
		return false
	}
	r.sharedMu.Lock()
	defer r.sharedMu.Unlock()
	r.unbindShared(ctx, ref.Project, ref.Service)
	return true
}

// teardownShared unbinds every shared server of a project being torn down.
func (r *Runtime) teardownShared(ctx context.Context, project string) {
	if r.opts.Teams == nil {
		return
	}
	bs := r.opts.Teams.BoundServices(project)
	if len(bs) == 0 {
		return
	}
	r.sharedMu.Lock()
	defer r.sharedMu.Unlock()
	for svc := range bs {
		r.unbindShared(ctx, project, svc)
	}
}

// sharedStatus is a status row for each of a project's bound services.
func (r *Runtime) sharedStatus(ctx context.Context, project string) []wire.ContainerState {
	if r.opts.Teams == nil {
		return nil
	}
	var out []wire.ContainerState
	for svc, srv := range r.opts.Teams.BoundServices(project) {
		cs := wire.ContainerState{Service: svc, Role: "service", State: "missing", Shared: srv.Key.Team}
		ci, err := r.Engine.Inspect(ctx, r.sharedContainer(srv.Key))
		if err == nil {
			cs.State, cs.Status, cs.Image = string(ci.State), "shared (team "+srv.Key.Team+")", ci.Image
			cs.Ports = labelPorts(ci.Labels)
		} else if !errors.Is(err, engine.ErrNotFound) && err != nil {
			cs.Status = err.Error()
		}
		out = append(out, cs)
	}
	return out
}
