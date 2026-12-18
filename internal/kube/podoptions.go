package kube

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/containerd/platforms"
	"github.com/docker/go-units"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/utils/ptr"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/wire"
)

// unsupported is the compose attributes a pod has no equivalent for
// (Caps.Unsupported). A service's alias Service selects one workload, so
// this engine runs one container of a service with replicas: the node
// runs one, and the laptop says so. A Deployment's pods always restart,
// so a service with restart no or on-failure restarts here too, and the
// laptop says that as well.
var unsupported = []string{"devices", "ulimits", "init", "stop_signal", "security_opt", "network_mode", "secrets", "replicas", "restart"}

// applyOptions sets a service's compose options on its pod. It refuses
// what a pod can't carry, and pull_policy never: a registry image is
// always checked with the registry here, so the kubelet asks for the pod's
// own login (Engine.pullSecret).
func applyOptions(pod *corev1.PodSpec, o engine.Options) error {
	if bad := unsupportedIn(o); len(bad) > 0 {
		return fmt.Errorf("a pod has no equivalent for %s", strings.Join(bad, ", "))
	}
	if o.PullPolicy == wire.PullNever {
		return fmt.Errorf("pull_policy never: Kubernetes agents always check a registry image with its registry")
	}
	c := &pod.Containers[0]
	c.WorkingDir, c.TTY, c.Stdin = o.WorkingDir, o.Tty, o.StdinOpen
	if len(o.CapAdd)+len(o.CapDrop) > 0 || o.Privileged || o.ReadOnly {
		if c.SecurityContext == nil {
			c.SecurityContext = &corev1.SecurityContext{}
		}
		sc := c.SecurityContext
		if len(o.CapAdd)+len(o.CapDrop) > 0 {
			sc.Capabilities = &corev1.Capabilities{Add: capNames(o.CapAdd), Drop: capNames(o.CapDrop)}
		}
		if o.Privileged {
			sc.Privileged = ptr.To(true)
		}
		if o.ReadOnly {
			sc.ReadOnlyRootFilesystem = ptr.To(true)
		}
	}
	if o.StopGracePeriod > 0 {
		pod.TerminationGracePeriodSeconds = ptr.To(int64(o.StopGracePeriod.Seconds()))
	}
	for _, k := range slices.Sorted(maps.Keys(o.Sysctls)) {
		if pod.SecurityContext == nil {
			pod.SecurityContext = &corev1.PodSecurityContext{}
		}
		pod.SecurityContext.Sysctls = append(pod.SecurityContext.Sysctls, corev1.Sysctl{Name: k, Value: o.Sysctls[k]})
	}
	if o.Hostname != "" {
		if errs := validation.IsDNS1123Label(o.Hostname); len(errs) > 0 {
			return fmt.Errorf("hostname %q: %s", o.Hostname, strings.Join(errs, "; "))
		}
		pod.Hostname = o.Hostname
	}
	pod.HostAliases = hostAliases(o.ExtraHosts)
	if err := memoryMounts(pod, o); err != nil {
		return err
	}
	return platformSelector(pod, o.Platform)
}

// unsupportedIn is the attributes o sets that a pod can't carry.
func unsupportedIn(o engine.Options) []string {
	names := (*wire.RunOptions)(&o).Names()
	return slices.DeleteFunc(names, func(n string) bool { return !slices.Contains(unsupported, n) })
}

// capNames is capabilities as a pod names them, without CAP_.
func capNames(caps []string) []corev1.Capability {
	out := make([]corev1.Capability, 0, len(caps))
	for _, c := range caps {
		out = append(out, corev1.Capability(strings.TrimPrefix(strings.ToUpper(c), "CAP_")))
	}
	return out
}

// hostAliases is extra_hosts ("name:ip") as a pod's, one per address.
func hostAliases(hosts []string) []corev1.HostAlias {
	byIP := map[string][]string{}
	for _, h := range hosts {
		name, ip, ok := strings.Cut(h, ":")
		if !ok {
			name, ip, _ = strings.Cut(h, "=")
		}
		byIP[ip] = append(byIP[ip], name)
	}
	var out []corev1.HostAlias
	for _, ip := range slices.Sorted(maps.Keys(byIP)) {
		out = append(out, corev1.HostAlias{IP: ip, Hostnames: byIP[ip]})
	}
	return out
}

// memoryMounts mounts tmpfs paths and a sized /dev/shm as memory-backed
// emptyDirs. A tmpfs's size= option becomes its size limit; its other
// options have no equivalent and are left out.
func memoryMounts(pod *corev1.PodSpec, o engine.Options) error {
	add := func(path string, size int64) {
		ed := &corev1.EmptyDirVolumeSource{Medium: corev1.StorageMediumMemory}
		if size > 0 {
			ed.SizeLimit = resource.NewQuantity(size, resource.BinarySI)
		}
		name := fmt.Sprintf("tmpfs-%d", len(pod.Volumes))
		pod.Volumes = append(pod.Volumes, corev1.Volume{Name: name, VolumeSource: corev1.VolumeSource{EmptyDir: ed}})
		c := &pod.Containers[0]
		c.VolumeMounts = append(c.VolumeMounts, corev1.VolumeMount{Name: name, MountPath: path})
	}
	for _, t := range o.Tmpfs {
		path, opts, _ := strings.Cut(t, ":")
		var size int64
		for _, opt := range strings.Split(opts, ",") {
			if v, ok := strings.CutPrefix(opt, "size="); ok {
				n, err := units.RAMInBytes(v)
				if err != nil {
					return fmt.Errorf("tmpfs %s: size %q: %w", path, v, err)
				}
				size = n
			}
		}
		add(path, size)
	}
	if o.ShmSize > 0 {
		add("/dev/shm", o.ShmSize)
	}
	return nil
}

// platformSelector keeps the pod on nodes of platform's OS and
// architecture. Kubernetes has no label for a variant, so it's left out.
func platformSelector(pod *corev1.PodSpec, platform string) error {
	if platform == "" {
		return nil
	}
	p, err := platforms.Parse(platform)
	if err != nil {
		return fmt.Errorf("platform %q: %w", platform, err)
	}
	pod.NodeSelector = map[string]string{corev1.LabelOSStable: p.OS, corev1.LabelArchStable: p.Architecture}
	return nil
}
