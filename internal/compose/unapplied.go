package compose

import (
	"fmt"
	"strings"

	"github.com/compose-spec/compose-go/v2/types"
)

// attr is one compose attribute and whether a service sets it.
type attr struct {
	name string
	on   bool
}

// names is the attributes in as that are set.
func names(as []attr) []string {
	var out []string
	for _, a := range as {
		if a.on {
			out = append(out, a.name)
		}
	}
	return out
}

// refuseUnapplied refuses what displacer can't run a service without:
// attributes that would tie it to one container on one machine, or that
// it doesn't run yet and the service would be wrong without.
func refuseUnapplied(sc types.ServiceConfig) error {
	if sc.ContainerName != "" {
		return fmt.Errorf("container_name: displacer names containers itself, and other services reach this one as %s; remove container_name", sc.Name)
	}
	if m := sc.NetworkMode; m != "" && m != "bridge" && m != "default" {
		return fmt.Errorf("network_mode %s: displacer runs each service on its project's own network, so it can be reached at its name wherever it runs", m)
	}
	for _, ns := range []attr{{"ipc", sharesNamespace(sc.Ipc)}, {"pid", sharesNamespace(sc.Pid)}, {"uts", sharesNamespace(sc.Uts)}} {
		if ns.on {
			return fmt.Errorf("%s: sharing the host's or another container's namespace ties a service to one machine, so displacer can't move it", ns.name)
		}
	}
	if sc.Scale != nil && *sc.Scale > 1 || sc.Deploy != nil && sc.Deploy.Replicas != nil && *sc.Deploy.Replicas > 1 {
		return fmt.Errorf("scale and deploy.replicas: displacer runs one container per service")
	}
	refused := names([]attr{
		{"volumes_from", len(sc.VolumesFrom) > 0},
		{"secrets", len(sc.Secrets) > 0},
		{"configs", len(sc.Configs) > 0},
		{"gpus", len(sc.Gpus) > 0},
		{"deploy.resources.reservations.devices", sc.Deploy != nil && sc.Deploy.Resources.Reservations != nil && len(sc.Deploy.Resources.Reservations.Devices) > 0},
		{"use_api_socket", sc.UseAPISocket},
		{"pre_start", len(sc.PreStart) > 0},
		{"post_start", len(sc.PostStart) > 0},
		{"pre_stop", len(sc.PreStop) > 0},
		{"provider", sc.Provider != nil},
		{"models", len(sc.Models) > 0},
	})
	if len(refused) > 0 {
		return fmt.Errorf("%s: displacer doesn't run this yet, and the service would be wrong without it", strings.Join(refused, ", "))
	}
	return nil
}

// sharesNamespace reports whether an ipc, pid or uts mode joins the host's
// namespace or another container's.
func sharesNamespace(mode string) bool {
	return mode == "host" || strings.HasPrefix(mode, "service:") || strings.HasPrefix(mode, "container:")
}

// warnUnapplied warns about each attribute displacer reads but doesn't
// apply, where the service still runs as it should for most purposes.
func warnUnapplied(sc types.ServiceConfig, warn func(string, ...any)) {
	ignored := names([]attr{
		{"annotations", len(sc.Annotations) > 0},
		{"blkio_config", sc.BlkioConfig != nil},
		{"cgroup", sc.Cgroup != ""},
		{"cgroup_parent", sc.CgroupParent != ""},
		{"cpu_count", sc.CPUCount != 0},
		{"cpu_percent", sc.CPUPercent != 0},
		{"cpu_period", sc.CPUPeriod != 0},
		{"cpu_quota", sc.CPUQuota != 0},
		{"cpu_rt_period", sc.CPURTPeriod != 0},
		{"cpu_rt_runtime", sc.CPURTRuntime != 0},
		{"cpu_shares", sc.CPUShares != 0},
		{"cpuset", sc.CPUSet != ""},
		{"credential_spec", sc.CredentialSpec != nil},
		{"develop", sc.Develop != nil},
		{"device_cgroup_rules", len(sc.DeviceCgroupRules) > 0},
		{"dns", len(sc.DNS) > 0},
		{"dns_opt", len(sc.DNSOpts) > 0},
		{"dns_search", len(sc.DNSSearch) > 0},
		{"domainname", sc.DomainName != ""},
		{"external_links", len(sc.ExternalLinks) > 0},
		{"group_add", len(sc.GroupAdd) > 0},
		{"ipc", sc.Ipc != "" && !sharesNamespace(sc.Ipc)},
		{"isolation", sc.Isolation != ""},
		{"links", aliasedLinks(sc.Links)},
		{"logging", sc.Logging != nil || sc.LogDriver != "" || len(sc.LogOpt) > 0},
		{"mac_address", sc.MacAddress != ""},
		{"mem_reservation", sc.MemReservation != 0},
		{"mem_swappiness", sc.MemSwappiness != 0},
		{"memswap_limit", sc.MemSwapLimit != 0},
		{"network_mode", sc.NetworkMode == "bridge"},
		{"oom_kill_disable", sc.OomKillDisable},
		{"oom_score_adj", sc.OomScoreAdj != 0},
		{"pids_limit", sc.PidsLimit != 0},
		{"pull_refresh_after", sc.PullRefreshAfter != ""},
		{"runtime", sc.Runtime != ""},
		{"storage_opt", len(sc.StorageOpt) > 0},
		{"umask", sc.Umask != nil},
		{"userns_mode", sc.UserNSMode != ""},
		{"volume_driver", sc.VolumeDriver != ""},
	})
	ignored = append(ignored, unappliedNetworks(sc)...)
	ignored = append(ignored, unappliedDeploy(sc)...)
	ignored = append(ignored, unappliedBuild(sc.Build)...)
	ignored = append(ignored, unappliedHealth(sc.HealthCheck)...)
	ignored = append(ignored, unappliedVolumes(sc.Volumes)...)
	switch sc.Restart {
	case "", types.RestartPolicyAlways, types.RestartPolicyUnlessStopped:
	default:
		ignored = append(ignored, "restart (displacer restarts a service unless it's stopped)")
	}
	for _, a := range ignored {
		warn("%s is not applied", a)
	}
}

// aliasedLinks reports whether a link names another service by an alias
// ("db:database"), which isn't applied. A plain link changes nothing:
// every service reaches every other by its name.
func aliasedLinks(links []string) bool {
	for _, l := range links {
		if svc, alias, ok := strings.Cut(l, ":"); ok && alias != svc {
			return true
		}
	}
	return false
}

// unappliedNetworks is what of a service's networks isn't applied: every
// service of a project shares one network here.
func unappliedNetworks(sc types.ServiceConfig) []string {
	for name, n := range sc.Networks {
		if name != "default" || n != nil && (len(n.Aliases) > 0 || n.Ipv4Address != "" || n.Ipv6Address != "" || n.MacAddress != "") {
			return []string{"networks (every service of a project shares one network)"}
		}
	}
	return nil
}

// unappliedDeploy is what of deploy isn't applied: only resources.limits'
// cpus and memory are.
func unappliedDeploy(sc types.ServiceConfig) []string {
	d := sc.Deploy
	if d == nil {
		return nil
	}
	r := d.Resources
	return prefixed("deploy.", names([]attr{
		{"mode", d.Mode != ""},
		{"labels", len(d.Labels) > 0},
		{"update_config", d.UpdateConfig != nil},
		{"rollback_config", d.RollbackConfig != nil},
		{"restart_policy", d.RestartPolicy != nil},
		{"placement", len(d.Placement.Constraints)+len(d.Placement.Preferences) > 0 || d.Placement.MaxReplicas != 0},
		{"endpoint_mode", d.EndpointMode != ""},
		{"resources.limits.pids", r.Limits != nil && r.Limits.Pids != 0},
		{"resources.reservations", r.Reservations != nil && (r.Reservations.NanoCPUs != 0 || r.Reservations.MemoryBytes != 0)},
	}))
}

// unappliedBuild is what of build isn't applied: context, dockerfile, args
// and target are.
func unappliedBuild(b *types.BuildConfig) []string {
	if b == nil {
		return nil
	}
	return prefixed("build.", names([]attr{
		{"dockerfile_inline", b.DockerfileInline != ""},
		{"ssh", len(b.SSH) > 0},
		{"secrets", len(b.Secrets) > 0},
		{"labels", len(b.Labels) > 0},
		{"cache_from", len(b.CacheFrom) > 0},
		{"cache_to", len(b.CacheTo) > 0},
		{"no_cache", b.NoCache},
		{"additional_contexts", len(b.AdditionalContexts) > 0},
		{"pull", b.Pull},
		{"extra_hosts", len(b.ExtraHosts) > 0},
		{"network", b.Network != ""},
		{"shm_size", b.ShmSize != 0},
		{"tags", len(b.Tags) > 0},
		{"ulimits", len(b.Ulimits) > 0},
		{"platforms", len(b.Platforms) > 0},
		{"privileged", b.Privileged},
		{"entitlements", len(b.Entitlements) > 0},
		{"isolation", b.Isolation != ""},
	}))
}

// unappliedHealth is what of a healthcheck isn't applied.
func unappliedHealth(h *types.HealthCheckConfig) []string {
	if h == nil || h.Disable {
		return nil
	}
	return prefixed("healthcheck.", names([]attr{
		{"start_period", h.StartPeriod != nil},
		{"start_interval", h.StartInterval != nil},
	}))
}

// unappliedVolumes is the volume options that aren't applied.
func unappliedVolumes(vs []types.ServiceVolumeConfig) []string {
	var out []string
	for _, v := range vs {
		out = append(out, prefixed("volumes "+v.Target+": ", names([]attr{
			{"consistency", v.Consistency != ""},
			{"bind.propagation", v.Bind != nil && v.Bind.Propagation != ""},
			{"bind.selinux", v.Bind != nil && v.Bind.SELinux != ""},
			{"volume.nocopy", v.Volume != nil && v.Volume.NoCopy},
			{"volume.subpath", v.Volume != nil && v.Volume.Subpath != ""},
		}))...)
	}
	return out
}

// prefixed is each name with p before it.
func prefixed(p string, names []string) []string {
	for i, n := range names {
		names[i] = p + n
	}
	return names
}
