package defaults

import (
	"fmt"
	"strings"

	"displacer.sh/displacer/internal/compose"
)

// Sources of a default placement.
const (
	FromFile     = "file"     // .displacer.yaml
	FromCompose  = "compose"  // x-displacer.placement in the compose file
	FromInferred = "inferred" // guessed from the compose file (Infer)
)

// Suggestion is a service's default placement as written (local, remote, a
// role or, from the compose file, a node name) and why.
type Suggestion struct {
	Placement string `json:"placement"`
	Source    string `json:"source"`
	Reason    string `json:"reason"`
}

// stores are image names of stateful services, which belong on a server.
var stores = []string{
	"postgres", "postgis", "timescaledb", "mysql", "mariadb", "mongo", "redis", "valkey",
	"elasticsearch", "opensearch", "minio", "garage", "kafka", "rabbitmq", "nats",
}

// Infer suggests where each service runs, from the compose file alone: an
// x-displacer.placement wins; bind mounts can't move, and code built from
// source is being worked on, so both stay local; data stores and services
// keeping data in named volumes go remote, when there is a remote to go to.
func Infer(p *compose.Project, haveRemote bool) map[string]Suggestion {
	out := make(map[string]Suggestion, len(p.Services))
	for name, s := range p.Services {
		out[name] = inferOne(s, haveRemote)
	}
	return out
}

// inferOne is Infer for one service.
func inferOne(s *compose.Service, haveRemote bool) Suggestion {
	if s.Placement != "" {
		return Suggestion{s.Placement, FromCompose, "x-displacer.placement in the compose file"}
	}
	local := func(why string) Suggestion { return Suggestion{Local, FromInferred, why} }
	remote := func(why string) Suggestion {
		if !haveRemote {
			return local(why + `, but "remote" names no server here`)
		}
		return Suggestion{Remote, FromInferred, why}
	}
	switch store := storeOf(s.Image); {
	case s.Tied() != "":
		return local(s.Tied() + ", which can't move")
	case s.Database != nil:
		return remote("a database (x-displacer.database)")
	case store != "":
		return remote("a data store (" + store + ")")
	case s.Build != nil:
		return local("built from source here")
	case hasNamedVolume(s):
		return remote("keeps data in named volumes")
	}
	return local("an app image")
}

// storeOf is the data store an image runs, or "": its repository's last
// path element, split on - and _, has a word that is a store's name, or
// that name plus up to two letters (postgresql, mongodb).
func storeOf(image string) string {
	if image == "" {
		return ""
	}
	name := image
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	if i := strings.IndexAny(name, ":@"); i >= 0 {
		name = name[:i]
	}
	for _, w := range strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return r == '-' || r == '_' }) {
		for _, st := range stores {
			if strings.HasPrefix(w, st) && len(w)-len(st) <= 2 {
				return st
			}
		}
	}
	return ""
}

// Stateful says why a service holds data worth keeping off a laptop (a
// database, a data store's image, named volumes), or "" if it doesn't.
func Stateful(s *compose.Service) string {
	switch store := storeOf(s.Image); {
	case s.Database != nil:
		return "a database (x-displacer.database)"
	case store != "":
		return "a data store (" + store + ")"
	case hasNamedVolume(s):
		return "keeps data in named volumes"
	}
	return ""
}

// hasNamedVolume reports whether s mounts a named volume that keeps data:
// any but a tmpfs.
func hasNamedVolume(s *compose.Service) bool {
	for _, v := range s.Volumes {
		if !v.Bind && v.Source != "" && !v.Made.Tmpfs() {
			return true
		}
	}
	return false
}

// Unkept is a data store whose data isn't kept anywhere that outlives
// its container: no named volume and no writable bind mount.
type Unkept struct {
	Service string
	What    string // "x-displacer.database", or the store its image runs: "postgres"
}

// UnkeptStores lists the services Infer takes for data stores (the same
// inference) that keep their data only in the container, by name.
func UnkeptStores(p *compose.Project) []Unkept {
	var out []Unkept
	for _, name := range p.SortedNames() {
		s := p.Services[name]
		what := storeOf(s.Image)
		if s.Database != nil {
			what = "x-displacer.database"
		}
		if what == "" || hasNamedVolume(s) || hasWritableBind(s) {
			continue
		}
		out = append(out, Unkept{Service: name, What: what})
	}
	return out
}

// hasWritableBind reports whether s bind-mounts a host path read-write.
func hasWritableBind(s *compose.Service) bool {
	for _, v := range s.Volumes {
		if v.Bind && !v.RO {
			return true
		}
	}
	return false
}

// Warning says what being in UnkeptStores means for u, as a warning to
// print.
func (u Unkept) Warning() string {
	return fmt.Sprintf("warning: %s looks like a data store (%s) but names no volume: its data lives in the container\n"+
		"         and is lost whenever it is recreated (a move, an update, down, a team base's rebuild).\n"+
		"         Give it a named volume at its data directory in the compose file.", u.Service, u.What)
}
