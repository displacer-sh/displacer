package compose

import (
	"fmt"
	"path"
	"strconv"

	"github.com/compose-spec/compose-go/v2/types"
)

// Secret is a file a service reads that compose puts in its container: a
// secret or a config. displacer reads it on this machine each time it
// runs the service, and the node it runs on puts the contents at Target
// in the container before it starts. So the service can move like any
// other, and an edit to the file reaches it at the next up or move.
type Secret struct {
	Kind string // "secret" or "config", for messages
	Name string // the compose secret's or config's name
	// File is the absolute path on this machine of a file source. It's ""
	// for one written inline (content:) or taken from the environment
	// (environment:), whose contents are Content.
	File    string
	Content []byte
	Target  string // absolute path in the container
	// Mode is the file's permission bits from the service's mode; 0 is
	// compose's default, 0444.
	Mode uint32
	// UID and GID own the file, as numbers; "" is root.
	UID, GID string
}

// String names the file, never its contents, which may be a credential.
func (s Secret) String() string { return fmt.Sprintf("%s %s at %s", s.Kind, s.Name, s.Target) }

// GoString is String, so %#v leaves the contents out too.
func (s Secret) GoString() string { return s.String() }

// sources is the sources compose allows each kind, for messages.
var sources = map[string]string{"secret": "file: or environment:", "config": "file:, content: or environment:"}

// fileRef is one of a service's secrets or configs, with the top-level
// definition it names.
type fileRef struct {
	kind string // "secret" or "config"
	ref  types.FileReferenceConfig
	def  types.FileObjectConfig
	ok   bool // the definition exists
}

// fileRefs is a service's secrets and then its configs.
func fileRefs(sc types.ServiceConfig, secrets types.Secrets, configs types.Configs) []fileRef {
	var out []fileRef
	for _, r := range sc.Secrets {
		def, ok := secrets[r.Source]
		out = append(out, fileRef{"secret", types.FileReferenceConfig(r), types.FileObjectConfig(def), ok})
	}
	for _, r := range sc.Configs {
		def, ok := configs[r.Source]
		out = append(out, fileRef{"config", types.FileReferenceConfig(r), types.FileObjectConfig(def), ok})
	}
	return out
}

// target is where compose puts a secret or config: /run/secrets/NAME or
// /NAME by default, and a relative target under the same directory.
func (f fileRef) target() string {
	t := f.ref.Target
	if t == "" {
		t = f.ref.Source
	}
	if path.IsAbs(t) {
		return path.Clean(t)
	}
	if f.kind == "secret" {
		return "/run/secrets/" + t
	}
	return "/" + t
}

// convertSecrets fills a service's Secrets from its secrets and configs.
// A file source is read when the service runs; content: and environment:
// are held as they were loaded (a secret may have no content:). A service with read_only: true can't have
// files put in it, so its file sources are read-only bind mounts instead,
// which keep it on this machine (Tied), and an inline one is refused.
func convertSecrets(s *Service, sc types.ServiceConfig, cp *types.Project) error {
	targets := map[string]string{}
	for _, f := range fileRefs(sc, cp.Secrets, cp.Configs) {
		what := f.kind + "s: " + f.ref.Source
		switch {
		case !f.ok:
			return fmt.Errorf("%s isn't in the top-level %ss", what, f.kind)
		case bool(f.def.External):
			return fmt.Errorf("%s is external, which only a swarm provides; give it a %s source", what, sources[f.kind])
		case f.def.Environment != "" && !hasEnv(cp.Environment, f.def.Environment):
			return fmt.Errorf("%s comes from environment variable %s, which isn't set", what, f.def.Environment)
		}
		target := f.target()
		if prev, dup := targets[target]; dup {
			return fmt.Errorf("%s: target %s is also %s's", what, target, prev)
		}
		targets[target] = f.kind + " " + f.ref.Source
		for _, id := range []struct{ name, v string }{{"uid", f.ref.UID}, {"gid", f.ref.GID}} {
			if _, err := strconv.ParseUint(id.v, 10, 32); id.v != "" && err != nil {
				return fmt.Errorf("%s: %s %q isn't a number", what, id.name, id.v)
			}
		}
		if s.Run != nil && s.Run.ReadOnly {
			if f.def.File == "" {
				return fmt.Errorf("%s: with read_only: true nothing can be copied into the container, and only a file: source can be mounted instead", what)
			}
			if f.ref.UID != "" || f.ref.GID != "" || f.ref.Mode != nil {
				s.Warnings = append(s.Warnings, fmt.Sprintf("%s %s: uid, gid and mode aren't applied with read_only: true; the file keeps its own", f.kind+"s", f.ref.Source))
			}
			s.Volumes = append(s.Volumes, Volume{Source: f.def.File, Target: target, Bind: true, RO: true, Secret: f.kind + " " + f.ref.Source})
			continue
		}
		sec := Secret{Kind: f.kind, Name: f.ref.Source, File: f.def.File, Target: target, UID: f.ref.UID, GID: f.ref.GID}
		if sec.File == "" {
			sec.Content = []byte(f.def.Content)
		}
		if f.ref.Mode != nil {
			if *f.ref.Mode < 0 || *f.ref.Mode > 0o7777 {
				return fmt.Errorf("%s: mode %o isn't a file mode", what, *f.ref.Mode)
			}
			sec.Mode = uint32(*f.ref.Mode)
		}
		s.Secrets = append(s.Secrets, sec)
	}
	return nil
}

// hasEnv reports whether env sets name, even to "".
func hasEnv(env types.Mapping, name string) bool {
	_, ok := env[name]
	return ok
}
