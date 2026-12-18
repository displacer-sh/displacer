package kube

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/utils/ptr"

	"displacer.sh/displacer/internal/engine"
)

// podSpec returns the pod that runs s. Registry images pull with the
// Always policy, so the kubelet checks this pod may pull it (see
// [Engine.pullSecret]). Built images are pinned by digest.
func podSpec(s engine.Spec) (corev1.PodSpec, error) {
	if s.NetworkOf != "" {
		return corev1.PodSpec{}, fmt.Errorf("%s: a pod can't join another workload's network (network_mode: service:X)", s.Name)
	}
	if s.NetworkMode != "" {
		// hostNetwork: true would put it on whichever cluster node the pod
		// lands on, sharing that node's ports with everything else there.
		return corev1.PodSpec{}, fmt.Errorf("%s: a pod doesn't run with network_mode %s here", s.Name, s.NetworkMode)
	}
	policy := corev1.PullAlways
	if s.Built {
		policy = corev1.PullIfNotPresent
	}
	c := corev1.Container{Name: mainContainer, Image: s.Image, Command: s.Entrypoint, Args: s.Cmd,
		ImagePullPolicy: policy}
	for _, kv := range s.Env {
		k, v, _ := strings.Cut(kv, "=")
		c.Env = append(c.Env, corev1.EnvVar{Name: k, Value: v})
	}
	for _, p := range s.Ports {
		c.Ports = append(c.Ports, corev1.ContainerPort{ContainerPort: int32(p), Protocol: corev1.ProtocolTCP})
	}
	if s.Memory > 0 || s.NanoCPUs > 0 {
		c.Resources.Limits = corev1.ResourceList{}
		if s.Memory > 0 {
			c.Resources.Limits[corev1.ResourceMemory] = *resource.NewQuantity(s.Memory, resource.BinarySI)
		}
		if s.NanoCPUs > 0 {
			c.Resources.Limits[corev1.ResourceCPU] = *resource.NewMilliQuantity(s.NanoCPUs/1e6, resource.DecimalSI)
		}
	}
	if s.User != "" {
		sc, err := securityContext(s.User)
		if err != nil {
			return corev1.PodSpec{}, fmt.Errorf("%s: %w", s.Name, err)
		}
		c.SecurityContext = sc
	}
	c.ReadinessProbe = probe(s.Health)
	pod := corev1.PodSpec{Containers: []corev1.Container{c}, EnableServiceLinks: ptr.To(false),
		TerminationGracePeriodSeconds: ptr.To[int64](10)}
	if err := applyOptions(&pod, s.Options); err != nil {
		return corev1.PodSpec{}, fmt.Errorf("%s: %w", s.Name, err)
	}
	return pod, nil
}

// securityContext returns compose's user: as a pod needs it, which is
// numeric.
func securityContext(user string) (*corev1.SecurityContext, error) {
	u, g, hasG := strings.Cut(user, ":")
	uid, err := strconv.ParseInt(u, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("user %q: Kubernetes needs a numeric uid", user)
	}
	sc := &corev1.SecurityContext{RunAsUser: &uid}
	if hasG {
		gid, err := strconv.ParseInt(g, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("user %q: Kubernetes needs a numeric gid", user)
		}
		sc.RunAsGroup = &gid
	}
	return sc, nil
}

// probe returns a compose healthcheck as a readiness probe. Its start
// period needs nothing more: a readiness probe that fails only holds the
// pod not ready, which the engine reports as starting, never unhealthy,
// so a slow start is waited out as Docker does in a start period.
func probe(h *engine.Healthcheck) *corev1.Probe {
	if h == nil || len(h.Test) == 0 {
		return nil
	}
	var cmd []string
	switch h.Test[0] {
	case "NONE":
		return nil
	case "CMD":
		cmd = h.Test[1:]
	case "CMD-SHELL":
		cmd = []string{"sh", "-c", strings.Join(h.Test[1:], " ")}
	default:
		cmd = h.Test
	}
	secs := func(d time.Duration, def int32) int32 {
		if d <= 0 {
			return def
		}
		return max(int32(d/time.Second), 1)
	}
	p := &corev1.Probe{ProbeHandler: corev1.ProbeHandler{Exec: &corev1.ExecAction{Command: cmd}},
		PeriodSeconds: secs(h.Interval, 10), TimeoutSeconds: secs(h.Timeout, 30), FailureThreshold: 3}
	if h.Retries > 0 {
		p.FailureThreshold = int32(h.Retries)
	}
	return p
}
