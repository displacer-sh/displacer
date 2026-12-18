package node

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/policy"
	"displacer.sh/displacer/internal/wire"
)

// allowHostReaching lets a person run a service whose settings reach past
// its container into the machine (hostReaching) only if the policy gives
// them host here, as it always does the team's owners and admins. Anyone
// who may run such a service is root on the machine, and so can read every
// other person's projects and every environment's secrets on it.
func (r *Runtime) allowHostReaching(ctx context.Context, s wire.ServiceSpec) error {
	reasons := hostReaching(s)
	if len(reasons) == 0 {
		return nil
	}
	if err := r.allow(ctx, policy.Host, wire.MRunService, s.Project, s.Service, s.Environment); err != nil {
		return fmt.Errorf("%s %s, which reaches this machine itself: only the team's owners and admins, or someone an admin grants host on this machine, may run that here (%w)",
			s.Service, strings.Join(reasons, ", "), err)
	}
	return nil
}

// hostReaching says, in compose's words, what in s reaches past its
// container into the machine: each a phrase that follows the service's
// name ("api sets privileged"). None is the safe answer for an ordinary
// service; anything a node can't tell is safe is listed.
func hostReaching(s wire.ServiceSpec) []string {
	var out []string
	if o := s.Run; o != nil {
		if o.Privileged {
			out = append(out, "sets privileged")
		}
		if len(o.Devices) > 0 {
			out = append(out, "maps devices "+strings.Join(o.Devices, ", "))
		}
		if caps := riskyCaps(o.CapAdd); len(caps) > 0 {
			out = append(out, "adds capabilities "+strings.Join(caps, ", "))
		}
		if opts := looseSecurityOpts(o.SecurityOpt); len(opts) > 0 {
			out = append(out, "sets security_opt "+strings.Join(opts, ", "))
		}
	}
	if s.NetworkMode == engine.NetworkHost {
		out = append(out, "uses network_mode: host")
	}
	for _, b := range s.Binds {
		if why := hostBind(s.Project, b); why != "" {
			out = append(out, why)
		}
	}
	names := make([]string, 0, len(s.VolumeOptions))
	for v := range s.VolumeOptions {
		names = append(names, v)
	}
	slices.Sort(names)
	for _, v := range names {
		if why := hostVolume(v, s.VolumeOptions[v]); why != "" {
			out = append(out, why)
		}
	}
	return out
}

// hostBind says how the bind b ("source:target[:mode]") reaches past the
// container: a path on the machine, the Docker socket above all, or a
// named volume that isn't one of project's own. "" for the project's own
// volume.
func hostBind(project, b string) string {
	src, _, _ := strings.Cut(b, ":")
	if strings.HasPrefix(src, "/") || strings.HasPrefix(src, ".") || strings.HasPrefix(src, "~") {
		if dockerSocket(src) {
			return "mounts the Docker socket (" + src + ")"
		}
		return "mounts the machine's " + src
	}
	if checkVolume(project, src) != nil {
		return "mounts volume " + src + ", which isn't this project's"
	}
	return ""
}

// dockerSocket reports whether a host path is, or holds, a Docker or
// containerd socket.
func dockerSocket(p string) bool {
	p = path.Clean(p)
	for _, s := range []string{"/var/run", "/run", "/var/run/docker.sock", "/run/docker.sock",
		"/run/containerd", "/var/run/containerd", "/run/user"} {
		if p == s {
			return true
		}
	}
	return strings.HasSuffix(p, ".sock") || strings.HasPrefix(p, "/run/user/")
}

// hostVolume says how a named volume made with o reaches past the
// container: a driver other than the engine's own, or driver_opts that
// mount something of the machine's (o: bind, a device, a network share).
// A tmpfs is the only kind of driver_opts that stays inside. "" when
// it's an ordinary volume.
func hostVolume(name string, o wire.VolumeOptions) string {
	if o.Driver != "" && o.Driver != "local" {
		return "makes volume " + name + " with driver " + o.Driver
	}
	if len(o.DriverOpts) == 0 || o.Tmpfs() {
		return ""
	}
	keys := make([]string, 0, len(o.DriverOpts))
	for k, v := range o.DriverOpts {
		keys = append(keys, k+": "+v)
	}
	slices.Sort(keys)
	return "makes volume " + name + " with driver_opts " + strings.Join(keys, ", ")
}

// safeCaps are the capabilities a container may add without reaching its
// machine: Docker's defaults, which adding changes nothing, and a few
// databases and search engines ask for that act only on the container's
// own processes (locking memory, raising their priority and limits).
var safeCaps = map[string]bool{
	"AUDIT_WRITE": true, "CHOWN": true, "DAC_OVERRIDE": true, "FOWNER": true, "FSETID": true,
	"KILL": true, "MKNOD": true, "NET_BIND_SERVICE": true, "NET_RAW": true, "SETFCAP": true,
	"SETGID": true, "SETPCAP": true, "SETUID": true, "SYS_CHROOT": true,
	"IPC_LOCK": true, "SYS_NICE": true, "SYS_RESOURCE": true,
}

// riskyCaps is the capabilities in add that aren't safeCaps: SYS_ADMIN,
// SYS_PTRACE, NET_ADMIN, SYS_MODULE, DAC_READ_SEARCH, ALL and the rest.
func riskyCaps(add []string) []string {
	var out []string
	for _, c := range add {
		k := strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(c)), "CAP_")
		if !safeCaps[k] {
			out = append(out, k)
		}
	}
	return out
}

// looseSecurityOpts is the security_opt entries that don't only tighten
// the container: anything but no-new-privileges and AppArmor's default
// profile, so seccomp or AppArmor unconfined, a custom seccomp profile,
// an SELinux label and systempaths=unconfined.
func looseSecurityOpts(opts []string) []string {
	var out []string
	for _, o := range opts {
		k := strings.ToLower(strings.TrimSpace(o))
		k = strings.Replace(k, ":", "=", 1)
		switch k {
		case "no-new-privileges", "no-new-privileges=true", "no-new-privileges=false", "apparmor=docker-default":
			continue
		}
		out = append(out, o)
	}
	return out
}
