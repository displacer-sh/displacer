package compose

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/compose-spec/compose-go/v2/types"

	"displacer.sh/displacer/internal/wire"
)

// convert turns a compose-go service into a displacer Service. secrets
// are the project's top-level secrets, which the service's refer to.
func convert(sc types.ServiceConfig, secrets types.Secrets) (*Service, error) {
	s := &Service{
		Name:       sc.Name,
		Image:      sc.Image,
		Command:    sc.Command,
		Entrypoint: sc.Entrypoint,
		User:       sc.User,
	}
	var ext serviceExt
	var err error
	if err = getExt(sc.Extensions, &ext); err != nil {
		return nil, err
	}
	if err := refuseUnapplied(sc); err != nil {
		return nil, err
	}
	warn := func(format string, args ...any) { s.Warnings = append(s.Warnings, fmt.Sprintf(format, args...)) }
	warnUnapplied(sc, warn)
	if s.NetworkOf, err = networkOf(sc.NetworkMode); err != nil {
		return nil, err
	}
	if s.Run, err = runOptions(sc, warn); err != nil {
		return nil, err
	}
	if ext.Placement != "" {
		if !validNodeName(ext.Placement) {
			return nil, fmt.Errorf("x-displacer.placement must be a node name (or local or remote), got %q", ext.Placement)
		}
		s.Placement = ext.Placement
	}

	if sc.Build != nil {
		s.Build = &Build{Context: sc.Build.Context, Dockerfile: sc.Build.Dockerfile, Target: sc.Build.Target}
		for k, v := range sc.Build.Args {
			if v != nil {
				if s.Build.Args == nil {
					s.Build.Args = map[string]string{}
				}
				s.Build.Args[k] = *v
			}
		}
	}
	if s.Image == "" && s.Build == nil {
		return nil, fmt.Errorf("needs image or build")
	}
	s.Env = environment(sc.Environment)

	if err := convertPorts(s, sc, warn); err != nil {
		return nil, err
	}
	if s.HTTPPort, err = httpPort(s, ext.HTTPPort); err != nil {
		return nil, err
	}
	if err := convertVolumes(s, sc.Volumes); err != nil {
		return nil, err
	}
	mounts, err := secretMounts(sc, secrets, warn)
	if err != nil {
		return nil, err
	}
	s.Volumes = append(s.Volumes, mounts...)
	if sc.ContainerName != "" && sc.ContainerName != sc.Name {
		s.Aliases = []string{sc.ContainerName}
	}
	for d := range sc.DependsOn {
		s.DependsOn = append(s.DependsOn, d)
	}
	sort.Strings(s.DependsOn)
	s.Healthcheck = healthcheck(sc.HealthCheck)
	if err := applyModes(s, ext); err != nil {
		return nil, err
	}
	s.Memory, s.CPUs = limits(sc)
	s.Migrate = ext.Migrate
	if s.Database, err = database(ext.Database, s); err != nil {
		return nil, err
	}
	return s, nil
}

// convertVolumes fills Volumes from binds and named volumes, and adds
// tmpfs volumes to the run options' tmpfs.
func convertVolumes(s *Service, vs []types.ServiceVolumeConfig) error {
	for _, v := range vs {
		switch v.Type {
		case types.VolumeTypeBind, types.VolumeTypeVolume, "":
			s.Volumes = append(s.Volumes, Volume{
				Source: v.Source,
				Target: v.Target,
				Bind:   v.Type == types.VolumeTypeBind,
				RO:     v.ReadOnly,
				NoCopy: v.Volume != nil && v.Volume.NoCopy,
			})
		case types.VolumeTypeTmpfs:
			if s.Run == nil {
				s.Run = &wire.RunOptions{}
			}
			s.Run.Tmpfs = append(s.Run.Tmpfs, tmpfsString(v))
		default:
			return fmt.Errorf("volumes %s: type %s isn't supported: use a bind mount or a named volume", v.Target, v.Type)
		}
	}
	return nil
}

// applyModes checks and sets the x-displacer keys that take one of a few
// words: fork, volumes, sleep and icon.
func applyModes(s *Service, ext serviceExt) error {
	switch ext.Fork {
	case "", ForkNever:
		s.Fork = ext.Fork
	default:
		return fmt.Errorf("x-displacer.fork must be never, got %q", ext.Fork)
	}
	switch ext.Volumes {
	case "", VolumesMove:
		s.VolumeMode = VolumesMove
	case VolumesFresh:
		s.VolumeMode = VolumesFresh
	default:
		return fmt.Errorf("x-displacer.volumes must be move or fresh, got %q", ext.Volumes)
	}
	switch ext.Sleep {
	case "", SleepNever:
		s.Sleep = ext.Sleep
	default:
		return fmt.Errorf("x-displacer.sleep must be never, got %q", ext.Sleep)
	}
	if ext.Icon != "" && !iconName.MatchString(ext.Icon) {
		return fmt.Errorf("x-displacer.icon must be a lowercase name such as redis or db, got %q", ext.Icon)
	}
	s.Icon = ext.Icon
	return nil
}

// limits is a service's memory (bytes) and CPU limits: deploy.resources.limits,
// else mem_limit and cpus.
func limits(sc types.ServiceConfig) (memory int64, cpus float64) {
	memory, cpus = int64(sc.MemLimit), float64(sc.CPUS)
	if sc.Deploy != nil && sc.Deploy.Resources.Limits != nil {
		l := sc.Deploy.Resources.Limits
		if l.MemoryBytes > 0 {
			memory = int64(l.MemoryBytes)
		}
		if l.NanoCPUs > 0 {
			cpus = float64(l.NanoCPUs)
		}
	}
	return memory, cpus
}

// convertPorts fills Ports and Published. displacer carries TCP only: a
// UDP port is left out with a warning, and the rest of the service runs.
func convertPorts(s *Service, sc types.ServiceConfig, warn func(string, ...any)) error {
	ports := map[int]bool{}
	for _, pc := range sc.Ports {
		if pc.Protocol != "" && pc.Protocol != "tcp" {
			warn("ports %d/%s is not published: displacer carries tcp only", pc.Target, pc.Protocol)
			continue
		}
		ports[int(pc.Target)] = true
		if pc.Published == "" {
			continue
		}
		host, err := strconv.Atoi(pc.Published)
		if err != nil {
			return fmt.Errorf("ports: published %q: %w (port ranges are not supported)", pc.Published, err)
		}
		if host != 0 {
			s.Published = append(s.Published, PortMapping{HostIP: pc.HostIP, Host: host, Container: int(pc.Target)})
		}
	}
	for _, e := range sc.Expose {
		if strings.HasSuffix(e, "/udp") {
			warn("expose %s is left out: displacer carries tcp only", e)
			continue
		}
		p, err := strconv.Atoi(strings.TrimSuffix(e, "/tcp"))
		if err != nil {
			return fmt.Errorf("expose %q: %w (port ranges are not supported)", e, err)
		}
		ports[p] = true
	}
	for p := range ports {
		s.Ports = append(s.Ports, p)
	}
	sort.Ints(s.Ports)
	return nil
}

// environment flattens the resolved environment to sorted KEY=value pairs;
// variables left without a value are dropped.
func environment(m types.MappingWithEquals) []string {
	var out []string
	for k, v := range m {
		if v != nil {
			out = append(out, k+"="+*v)
		}
	}
	sort.Strings(out)
	return out
}

// healthcheck converts a service's health check. A disabled or empty one
// is nil.
func healthcheck(h *types.HealthCheckConfig) *Healthcheck {
	if h == nil || h.Disable || len(h.Test) == 0 {
		return nil
	}
	out := &Healthcheck{Test: h.Test}
	if h.Interval != nil {
		out.Interval = time.Duration(*h.Interval)
	}
	if h.Timeout != nil {
		out.Timeout = time.Duration(*h.Timeout)
	}
	if h.Retries != nil {
		out.Retries = int(*h.Retries)
	}
	return out
}

// validNodeName reports whether s is lowercase letters, digits and dashes.
func validNodeName(s string) bool {
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return s != ""
}

// iconName is what x-displacer.icon may hold: a Simple Icons slug or a
// category name.
var iconName = regexp.MustCompile(`^[a-z0-9]{1,40}$`)
