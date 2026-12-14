package daemon

import (
	"fmt"
	"path/filepath"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/defaults"
	"displacer.sh/displacer/internal/instance"
)

// instanceDefaults reads an instance's .displacer.yaml and, for a base,
// its user's roles. A worktree's .displacer.yaml overrides its base's;
// roles are the user's, kept with the base.
func instanceDefaults(ident instance.Identity, proj *compose.Project) (*defaults.File, defaults.Roles, error) {
	if ident.IsOverlay() {
		defs, err := defaults.Load(proj.Dir)
		return defs, nil, err
	}
	return loadDefaults(filepath.Dir(ident.BaseFile))
}

// remoteNode is the node "remote" means for an instance: the one named at
// `up`, else in the compose file, else in the user's roles for the project
// (.displacer/roles.json), else the base's, else the only team machine.
// With no machine, or several and none named, it means nothing, and why is
// the reason: only a service placed "remote" fails, with it. A stale
// roles.json is no reason to fail `up` either.
func (d *Daemon) remoteNode(ref, fromFile, fromRoles string, base *controller.Controller) (remote, why string, err error) {
	return remoteIn(d.findServer, ref, fromFile, fromRoles, base)
}

// remoteIn is remoteNode with find resolving a server.
func remoteIn(find func(string) (server, error), ref, fromFile, fromRoles string, base *controller.Controller) (remote, why string, err error) {
	if ref == "" {
		ref = fromFile
	}
	soft := false
	if ref == "" && fromRoles != "" {
		ref, soft = fromRoles, true
	}
	if ref == "" && base != nil {
		return base.Remote(), base.NoRemote(), nil
	}
	a, err := find(ref)
	if err != nil {
		if ref == "" || soft {
			return "", err.Error(), nil
		}
		return "", "", err
	}
	return a.Name, "", nil
}

// loadDefaults reads a base project's .displacer.yaml and its user's roles.
func loadDefaults(dir string) (*defaults.File, defaults.Roles, error) {
	f, err := defaults.Load(dir)
	if err != nil {
		return nil, nil, err
	}
	r, err := defaults.LoadRoles(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", filepath.Join(defaults.StateDir(dir), "roles.json"), err)
	}
	return f, r, nil
}

// resolveRoles maps each role to the name of the server it names; a
// role naming no server is left out, and runs its services here. The
// remote role is the controller's Remote and is left out too.
func (d *Daemon) resolveRoles(r defaults.Roles) map[string]string {
	out := map[string]string{}
	for role, ref := range r {
		if role == defaults.Remote {
			continue
		}
		if a, err := d.findServer(ref); err == nil && ref != "" {
			out[role] = a.Name
		} else {
			d.note("role %s: %s isn't a team machine", role, ref)
		}
	}
	return out
}
