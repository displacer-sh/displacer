package kube

import (
	"fmt"
	"net/netip"
	"sort"
	"strconv"
	"time"

	units "github.com/docker/go-units"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"displacer.sh/displacer/internal/engine"
)

// workloadOf returns a workload as the engine reports it, from its object
// and its pods. States and Status read as Docker's do, since displacer
// shows them and reads "Exited (0)" for a job that ran. A Deployment
// scaled to zero is a stopped workload, so it reads as exited.
func workloadOf(o object, pods []corev1.Pod, now time.Time) engine.Workload {
	w := engine.Workload{ID: o.ann[annName], Name: o.ann[annName], Labels: displacerLabels(o.ann), Ports: map[int]string{}}
	var tmpl corev1.PodSpec
	if o.dep != nil {
		tmpl = o.dep.Spec.Template.Spec
	} else {
		tmpl = o.job.Spec.Template.Spec
	}
	if len(tmpl.Containers) > 0 {
		w.Image = tmpl.Containers[0].Image
	}
	p := current(pods)
	switch {
	case p == nil && o.job != nil && o.job.Status.Succeeded > 0:
		w.State, w.Status = engine.StateExited, "Exited (0) "+ago(o.job.Status.CompletionTime, now)
	case p == nil && o.dep != nil && o.dep.Spec.Replicas != nil && *o.dep.Spec.Replicas == 0 && o.dep.Status.ObservedGeneration > 0:
		w.State, w.Status = engine.StateExited, "Exited (0)"
	case p == nil:
		w.State, w.Status = engine.StateCreated, "Created"
	default:
		podState(&w, p, tmpl, now)
	}
	return w
}

// current is the pod that is the workload now: not being deleted, the
// newest first.
func current(pods []corev1.Pod) *corev1.Pod {
	var live []*corev1.Pod
	for i := range pods {
		if pods[i].DeletionTimestamp == nil {
			live = append(live, &pods[i])
		}
	}
	if len(live) == 0 {
		return nil
	}
	sort.Slice(live, func(i, j int) bool { return live[j].CreationTimestamp.Before(&live[i].CreationTimestamp) })
	return live[0]
}

// podState fills w from its pod. A container that can't pull its image is
// dead, not pending. The kubelet would retry for good, but a refused login
// or a wrong name fails a Docker pull at once too.
func podState(w *engine.Workload, p *corev1.Pod, tmpl corev1.PodSpec, now time.Time) {
	w.ImageID = ""
	if ip, err := netip.ParseAddr(p.Status.PodIP); err == nil {
		w.IPs = []netip.Addr{ip}
		for _, c := range tmpl.Containers {
			for _, cp := range c.Ports {
				w.Ports[int(cp.ContainerPort)] = netip.AddrPortFrom(ip, uint16(cp.ContainerPort)).String()
			}
		}
	}
	var cs *corev1.ContainerStatus
	for i := range p.Status.ContainerStatuses {
		if p.Status.ContainerStatuses[i].Name == mainContainer {
			cs = &p.Status.ContainerStatuses[i]
		}
	}
	if cs != nil {
		w.ImageID, w.Restarts = cs.ImageID, int(cs.RestartCount)
	}
	switch {
	case cs != nil && cs.State.Running != nil:
		w.State, w.Status = engine.StateRunning, "Up "+units.HumanDuration(now.Sub(cs.State.Running.StartedAt.Time))
		if hasProbe(tmpl) {
			w.Health = engine.HealthStarting
			if cs.Ready {
				w.Health = engine.HealthHealthy
			}
			w.Status += " (" + w.Health + ")"
		}
	case cs != nil && cs.State.Terminated != nil:
		t := cs.State.Terminated
		w.State, w.ExitCode = engine.StateExited, int(t.ExitCode)
		w.Status = "Exited (" + strconv.Itoa(int(t.ExitCode)) + ") " + ago(&t.FinishedAt, now)
		if p.Spec.RestartPolicy != corev1.RestartPolicyNever {
			w.State = engine.StateRestarting
		}
	case cs != nil && cs.State.Waiting != nil && pullFailed[cs.State.Waiting.Reason]:
		w.State, w.Status = engine.StateDead, "Can't pull its image: "+cs.State.Waiting.Message
	case cs != nil && cs.State.Waiting != nil && cs.State.Waiting.Reason == "CrashLoopBackOff":
		w.State, w.Status = engine.StateRestarting, "Restarting: "+cs.State.Waiting.Message
	default:
		w.State, w.Status = engine.StateCreated, pending(p, cs)
	}
}

// pullFailed is the waiting reasons of a container whose image won't pull.
var pullFailed = map[string]bool{"ErrImagePull": true, "ImagePullBackOff": true, "InvalidImageName": true}

// pending says why a pod isn't running yet: its container's waiting
// reason (ImagePullBackOff), else the scheduler's.
func pending(p *corev1.Pod, cs *corev1.ContainerStatus) string {
	if cs != nil && cs.State.Waiting != nil && cs.State.Waiting.Reason != "" {
		return fmt.Sprintf("Pending: %s %s", cs.State.Waiting.Reason, cs.State.Waiting.Message)
	}
	for _, c := range p.Status.Conditions {
		if c.Status == corev1.ConditionFalse && c.Reason != "" {
			return fmt.Sprintf("Pending: %s %s", c.Reason, c.Message)
		}
	}
	return "Pending"
}

// hasProbe reports whether the pod's main container has a readiness probe:
// a compose healthcheck.
func hasProbe(s corev1.PodSpec) bool {
	return len(s.Containers) > 0 && s.Containers[0].ReadinessProbe != nil
}

// ago is Docker's "2 hours ago" for t; "" when t is unset.
func ago(t *metav1.Time, now time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return units.HumanDuration(now.Sub(t.Time)) + " ago"
}
