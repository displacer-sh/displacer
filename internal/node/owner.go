package node

import (
	"context"
	"fmt"
	"net"
	"strings"

	"displacer.sh/displacer/internal/registry"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// LabelOwner is set on an owned runtime's resources and names whose they
// are. The package doc's "Owners" section says how owners are kept apart.
const LabelOwner = "io.displacer.owner"

// ownerOf is whose project a stream from p is about: a controller's own,
// or, from another agent, the owner it names. It is how a device's owner
// is found when Options.OwnerOf is nil (personOf): its certificate's.
func ownerOf(p *tunnel.Peer, named string) string {
	if p.Auth.Owner != "" {
		return p.Auth.Owner
	}
	return named
}

// scope is owner o's project p on this node.
func (r *Runtime) scope(o, p string) string {
	if !r.opts.Owned || o == "" || p == "" {
		return p
	}
	return o + "." + p
}

// unscope splits a project as this node names it into its owner and the
// owner's own name for it.
func (r *Runtime) unscope(p string) (owner, project string) {
	if !r.opts.Owned {
		return "", p
	}
	o, rest, ok := strings.Cut(p, ".")
	if !ok || len(o) != tunnel.OwnerIDLen || strings.Trim(o, "0123456789abcdef") != "" {
		return "", p
	}
	return o, rest
}

// scopeVolume is owner o's volume v of project p: dx_<project>_… becomes
// dx_<owner>.<project>_…. Anything else is left for checkVolume to refuse.
func (r *Runtime) scopeVolume(o, p, v string) string {
	if sp := r.scope(o, p); sp != p && strings.HasPrefix(v, "dx_"+p+"_") {
		return "dx_" + sp + "_" + strings.TrimPrefix(v, "dx_"+p+"_")
	}
	return v
}

// unscopeVolume is scopeVolume undone, for answers to the owner.
func (r *Runtime) unscopeVolume(scoped, v string) string {
	if _, p := r.unscope(scoped); p != scoped && strings.HasPrefix(v, "dx_"+scoped+"_") {
		return "dx_" + p + "_" + strings.TrimPrefix(v, "dx_"+scoped+"_")
	}
	return v
}

// scopeImage is owner o's tag for an image built here: two owners'
// builds of the same project must not replace each other's.
func (r *Runtime) scopeImage(o, image string) string {
	if !r.opts.Owned || o == "" {
		return image
	}
	return o + "/" + image
}

// scopeService takes a service spec as owner o's.
func (r *Runtime) scopeService(o string, s *wire.ServiceSpec) {
	p := s.Project
	s.Project = r.scope(o, p)
	if !s.Pull {
		s.Image = r.scopeImage(o, s.Image)
	}
	for i, b := range s.Binds {
		src, rest, ok := strings.Cut(b, ":")
		if !ok {
			continue
		}
		if scoped := r.scopeVolume(o, p, src); scoped != src {
			s.Binds[i] = scoped + ":" + rest
		}
	}
	scoped := func(v string) string { return r.scopeVolume(o, p, v) }
	for i, v := range s.Sources {
		s.Sources[i] = scoped(v)
	}
	s.VolumeRequests = renameKeys(s.VolumeRequests, scoped)
	s.VolumeOptions = renameKeys(s.VolumeOptions, scoped)
}

// renameKeys is m with each key k as to(k); nil stays nil.
func renameKeys[V any](m map[string]V, to func(string) string) map[string]V {
	if m == nil {
		return nil
	}
	out := make(map[string]V, len(m))
	for k, v := range m {
		out[to(k)] = v
	}
	return out
}

// peerDial reaches a service on another node for one of this node's
// projects, telling it whose project that is.
func (r *Runtime) peerDial(ctx context.Context, target, project, service string, port int) (net.Conn, error) {
	o, p := r.unscope(project)
	return r.Peers(ctx, target, o, p, service, port)
}

// checkPull refuses, on an owned runtime, to pull or run as a registry
// image anything in an owner's namespace (scopeImage): "1a2b3c4d5e6f/x" is
// that owner's build here, and on Docker Hub it is whoever registered the
// account "1a2b3c4d5e6f". Pulling it would let anyone plant an image under
// an owner's tag, and running it as a "registry" image would let one owner
// run another's build.
func (r *Runtime) checkPull(image string) error {
	if !r.opts.Owned {
		return nil
	}
	if ns := registry.HubNamespace(image); len(ns) == tunnel.OwnerIDLen && strings.Trim(ns, "0123456789abcdef") == "" {
		return fmt.Errorf("image %s is in an owner's namespace here: only that owner's builds make it", image)
	}
	return nil
}
