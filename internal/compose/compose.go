package compose

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"displacer.sh/displacer/internal/wire"
)

// Placement aliases a service may use in x-displacer.placement; any other
// value is a node name.
const (
	PlacementLocal  = "local"
	PlacementRemote = "remote"
)

// DefaultFiles are the names FindFile looks for, in order.
var DefaultFiles = []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"}

// Project is a loaded compose project.
type Project struct {
	Name     string
	Dir      string
	File     string // absolute path of the compose file
	Remote   string // x-displacer.remote: a team machine's name or address
	Services map[string]*Service
}

// Service is one compose service in the shape displacer runs it.
type Service struct {
	Name       string
	Image      string
	Build      *Build
	Command    []string
	Entrypoint []string
	User       string // compose user: the container runs as it; "" is the image's
	// NoSync is x-displacer.sync: false: its bind mounts of source stay
	// bind mounts, and keep it on the laptop.
	NoSync    bool
	Env       []string
	Ports     []int         // all container ports (published + exposed), sorted
	Published []PortMapping // host routes on the laptop
	Volumes   []Volume
	// Secrets are its secrets and configs, which go with it (secrets.go).
	Secrets     []Secret
	Healthcheck *Healthcheck
	DependsOn   []string // sorted
	// Healthy is the DependsOn whose condition is service_healthy, sorted:
	// this service starts once they are healthy, where it starts once the
	// rest have started (and its jobs, JobFor on theirs, have finished).
	Healthy []string
	// JobFor is, for a one-shot service, the services that wait on it
	// with condition: service_completed_successfully, sorted. It runs to
	// exit 0 once per start rather than staying up, on the node of the
	// first of them (see jobs.go). Empty for every other service.
	JobFor    []string
	Placement string // x-displacer.placement: a node name, local or remote; "" if unset
	HTTPPort  int    // the container port the host router serves; 0 if none (see httpport.go)
	// Database is x-displacer.database: this service is a database server
	// whose overlays each get their own database. Nil for other services.
	Database *Database
	// Fork is x-displacer.fork: "never" keeps displacer from suggesting
	// this service be forked (an explicit fork still works).
	Fork string
	// VolumeMode is x-displacer.volumes: VolumesMove (the default) copies
	// the service's named volumes when it changes node; VolumesFresh uses
	// the new node's own.
	VolumeMode string
	// Sleep is x-displacer.sleep: SleepNever keeps an agent from stopping
	// the service when it has had no traffic for a while.
	Sleep string
	// Icon is x-displacer.icon: the mark the UI shows for the service, in
	// place of the one it works out from the image (a Simple Icons slug,
	// such as redis, or a category, such as db).
	Icon string
	// Memory (bytes) and CPUs are the service's resource limits, from
	// deploy.resources.limits or mem_limit and cpus; 0 if it names none.
	Memory int64
	CPUs   float64
	// Migrate is x-displacer.migrate: a command run in the service's
	// container on a team base each time main moves, once the base's
	// services are up (the app's migrations).
	Migrate []string
	// Run is the rest of the compose settings for how its container runs
	// (working_dir, cap_add, tmpfs and the like); nil if it sets none.
	Run *wire.RunOptions
	// NetworkOf is the service whose network it shares (network_mode:
	// service:X, netshare.go); "" for the project's own network.
	NetworkOf string
	// NetworkMode is NetworkHost or NetworkNone for a service that runs
	// outside the project's network (hostnet.go); "" for the rest.
	NetworkMode string
	// Aliases are the service's other names in its project's network:
	// its container_name. displacer names the container itself, but other
	// services may reach this one by that name.
	Aliases []string
	// Replicas is how many containers run the service, compose's
	// deploy.replicas or scale: at least 1. They run on one node, behind
	// the service's one name, and move together (replicas.go).
	Replicas int
	// Restart is compose's restart policy: wire.RestartNo, RestartAlways
	// or "on-failure[:N]", and "" for unless-stopped or none set. With no
	// or on-failure the service is done once it exits 0, like a job
	// (RunsOnce). A job runs with no restart policy whatever this says.
	Restart string
	// Warnings name the compose attributes the service sets that
	// displacer reads but doesn't apply (unapplied.go).
	Warnings []string
}

// SleepNever is x-displacer.sleep: never.
const SleepNever = "never"

// Volume modes (x-displacer.volumes).
const (
	VolumesMove  = "move"
	VolumesFresh = "fresh"
)

// Build is a service's build section.
type Build struct {
	Context    string // absolute
	Dockerfile string
	// Args are build.args, resolved; an arg left without a value is
	// dropped, as Docker drops it. Target is build.target.
	Args   map[string]string
	Target string
}

// PortMapping is one published port.
type PortMapping struct {
	HostIP    string
	Host      int
	Container int
	// Replica is the one of the service's replicas the host port reaches,
	// from 1, when a published range gives each its own port
	// ("8080-8082:80"); 0 reaches whichever is ready next.
	Replica int
}

// Volume is one service mount.
type Volume struct {
	Source string // named volume, or absolute host path when Bind
	Target string
	Bind   bool
	RO     bool
	// Size is the named volume's x-displacer.size in bytes; 0 if it
	// names none (see volumesize.go).
	Size int64
	// Cache is a named volume's x-displacer.cache: what it holds can be
	// made again, so a move may leave it behind (see volumesize.go).
	Cache bool
	// NoCopy is a named volume mounted without Docker's copy of what the
	// image has at Target into it when it's empty: compose's volume.nocopy,
	// or a volume a job this service waits on prepares (see jobs.go).
	NoCopy bool
	// Made is how a named volume is made: the top-level volume's driver,
	// driver_opts and labels (see volumeopts.go). Zero is a plain local
	// volume.
	Made wire.VolumeOptions
	// Secret names the secret or config a bind mount is ("secret pw",
	// "config nginx"), for a service whose root filesystem is read_only
	// (secrets.go); "" for any other mount.
	Secret string
	// Sync is a bind mount of the project's source, which a node other
	// than the laptop mounts a synced copy of (source.go).
	Sync bool
}

// Healthcheck is a service's health check.
type Healthcheck struct {
	Test          []string
	Interval      time.Duration
	Timeout       time.Duration
	Retries       int
	StartPeriod   time.Duration // checks that fail in it don't count
	StartInterval time.Duration // between checks in StartPeriod
}

// HasBind reports whether the service bind-mounts host paths, besides
// its synced source, which another node holds a copy of.
func (s *Service) HasBind() bool {
	for _, v := range s.Volumes {
		if v.Bind && !v.Sync {
			return true
		}
	}
	return false
}

// Warnings is every service's warnings, each starting with its service's
// name, in service order.
func (p *Project) Warnings() []string {
	var out []string
	for _, n := range p.SortedNames() {
		for _, w := range p.Services[n].Warnings {
			out = append(out, "service "+n+": "+w)
		}
	}
	return out
}

// SortedNames returns service names in a stable order.
func (p *Project) SortedNames() []string {
	names := make([]string, 0, len(p.Services))
	for n := range p.Services {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// FindFile returns the compose file in dir, or an error if there is none.
func FindFile(dir string) (string, error) {
	for _, f := range DefaultFiles {
		p := filepath.Join(dir, f)
		if _, err := os.Stat(p); err == nil {
			return filepath.Abs(p)
		}
	}
	return "", fmt.Errorf("no compose file in %s; use -f", dir)
}

// StartOrder returns services with dependencies first (stable, alphabetical
// among peers). It's a plain depth-first sort rather than compose-go's graph
// package, whose concurrent walk gives no stable order.
func (p *Project) StartOrder() ([]string, error) {
	const visiting, done = 1, 2
	var order []string
	state := map[string]int{}
	var visit func(string) error
	visit = func(n string) error {
		switch state[n] {
		case visiting:
			return fmt.Errorf("depends_on cycle at %q", n)
		case done:
			return nil
		}
		state[n] = visiting
		deps := append([]string(nil), p.Services[n].DependsOn...)
		sort.Strings(deps)
		for _, d := range deps {
			if err := visit(d); err != nil {
				return err
			}
		}
		state[n] = done
		order = append(order, n)
		return nil
	}
	for _, n := range p.SortedNames() {
		if err := visit(n); err != nil {
			return nil, err
		}
	}
	return order, nil
}
