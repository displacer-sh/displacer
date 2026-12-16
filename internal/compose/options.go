package compose

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/containerd/platforms"

	"displacer.sh/displacer/internal/wire"
)

// runOptions is a service's compose settings for how its container runs,
// beyond what Service holds itself; nil if it sets none. warn collects
// what is read but only partly applied.
func runOptions(sc types.ServiceConfig, warn func(string, ...any)) (*wire.RunOptions, error) {
	o := &wire.RunOptions{
		WorkingDir: sc.WorkingDir,
		CapAdd:     sc.CapAdd, CapDrop: sc.CapDrop,
		Privileged: sc.Privileged, ReadOnly: sc.ReadOnly,
		SecurityOpt: sc.SecurityOpt,
		ShmSize:     int64(sc.ShmSize),
		Init:        sc.Init,
		StopSignal:  sc.StopSignal,
		Tty:         sc.Tty, StdinOpen: sc.StdinOpen,
		Hostname: sc.Hostname,
		Tmpfs:    slices.Clone([]string(sc.Tmpfs)),
	}
	if len(sc.Labels) > 0 {
		for k := range sc.Labels {
			if strings.HasPrefix(k, "io.displacer.") {
				return nil, fmt.Errorf("labels: %s: io.displacer.* labels are displacer's own", k)
			}
		}
		o.Labels = maps.Clone(map[string]string(sc.Labels))
	}
	if len(sc.Sysctls) > 0 {
		o.Sysctls = maps.Clone(map[string]string(sc.Sysctls))
	}
	if sc.StopGracePeriod != nil {
		o.StopGracePeriod = time.Duration(*sc.StopGracePeriod)
	}
	if len(sc.ExtraHosts) > 0 {
		o.ExtraHosts = sc.ExtraHosts.AsList(":")
		slices.Sort(o.ExtraHosts)
	}
	for _, d := range sc.Devices {
		o.Devices = append(o.Devices, deviceString(d))
	}
	for _, name := range slices.Sorted(maps.Keys(sc.Ulimits)) {
		o.Ulimits = append(o.Ulimits, ulimitString(name, sc.Ulimits[name]))
	}
	if sc.Platform != "" {
		if _, err := platforms.Parse(sc.Platform); err != nil {
			return nil, fmt.Errorf("platform %q: %w", sc.Platform, err)
		}
		o.Platform = sc.Platform
	}
	var err error
	if o.PullPolicy, err = pullPolicy(sc.PullPolicy, warn); err != nil {
		return nil, err
	}
	if len(o.Names()) == 0 {
		return nil, nil
	}
	return o, nil
}

// pullPolicy is compose's pull_policy as a node acts on it: build is what
// displacer does for a service with a build section anyway, and the
// refresh policies (daily, weekly, every_<duration>, refresh) pull only
// what's missing, with a warning.
func pullPolicy(p string, warn func(string, ...any)) (string, error) {
	switch p {
	case "", types.PullPolicyMissing, types.PullPolicyIfNotPresent, types.PullPolicyBuild:
		return "", nil
	case types.PullPolicyAlways, types.PullPolicyNever:
		return p, nil
	case types.PullPolicyRefresh, "daily", "weekly":
	default:
		if !strings.HasPrefix(p, "every_") {
			return "", fmt.Errorf("pull_policy %q: want always, never, missing, if_not_present or build", p)
		}
	}
	warn("pull_policy %s is applied as missing: displacer doesn't refresh images on a schedule", p)
	return "", nil
}

// deviceString is a device as Docker's --device writes it.
func deviceString(d types.DeviceMapping) string {
	s := d.Source
	if d.Target != "" || d.Permissions != "" {
		s += ":" + d.Target
	}
	if d.Permissions != "" {
		s += ":" + d.Permissions
	}
	return s
}

// ulimitString is a ulimit as Docker's --ulimit writes it.
func ulimitString(name string, u *types.UlimitsConfig) string {
	if u.Single != 0 {
		return name + "=" + strconv.Itoa(u.Single)
	}
	return name + "=" + strconv.Itoa(u.Soft) + ":" + strconv.Itoa(u.Hard)
}

// tmpfsString is a tmpfs volume as Docker's --tmpfs writes it.
func tmpfsString(v types.ServiceVolumeConfig) string {
	var opts []string
	if v.Tmpfs != nil && v.Tmpfs.Size > 0 {
		opts = append(opts, "size="+strconv.FormatInt(int64(v.Tmpfs.Size), 10))
	}
	if v.Tmpfs != nil && v.Tmpfs.Mode != 0 {
		opts = append(opts, "mode="+strconv.FormatUint(uint64(v.Tmpfs.Mode), 8))
	}
	if v.ReadOnly {
		opts = append(opts, "ro")
	}
	if len(opts) == 0 {
		return v.Target
	}
	return v.Target + ":" + strings.Join(opts, ",")
}
