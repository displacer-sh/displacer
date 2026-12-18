package kube

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
	"k8s.io/utils/ptr"

	"displacer.sh/displacer/internal/engine"
)

// nsWait bounds waiting for a namespace being deleted to go, so it can be
// made again (`displacer down` then `up`).
const nsWait = 2 * time.Minute

// EnsureScope makes scope's namespace if it is missing. The node's
// listeners and the stand-ins' target are both the agent's pod address.
// A namespace an older agent made is isolated now, one kept only for its
// volumes is in use again, and one still being deleted from an earlier
// teardown is waited for, up to nsWait.
func (e *Engine) EnsureScope(ctx context.Context, scope string, labels map[string]string) (engine.Scope, error) {
	name := nsName(scope)
	sc := engine.Scope{Name: scope, ListenHost: e.addr, TargetHost: e.addr}
	deadline := time.Now().Add(nsWait)
	for {
		ns, err := e.cs.CoreV1().Namespaces().Get(ctx, name, metav1.GetOptions{})
		switch {
		case err == nil && ns.Status.Phase != corev1.NamespaceTerminating:
			if !isolated(ns) {
				if err := e.isolate(ctx, name); err != nil {
					return sc, fmt.Errorf("namespace %s: %w", name, err)
				}
			}
			if ns.Annotations[annRemoved] != "" {
				return sc, e.markRemoved(ctx, name, false)
			}
			return sc, nil
		case err == nil:
			if time.Now().After(deadline) {
				return sc, fmt.Errorf("namespace %s is still being deleted", name)
			}
			select {
			case <-ctx.Done():
				return sc, ctx.Err()
			case <-time.After(time.Second):
			}
			continue
		case !apierrors.IsNotFound(err):
			return sc, err
		}
		l := kubeLabels(labels)
		for k, v := range podSecurity() {
			l[k] = v
		}
		l[labelManaged] = "true"
		_, err = e.cs.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
			Name: name, Labels: l, Annotations: annotate(scope, labels)}}, metav1.CreateOptions{})
		if err != nil && !apierrors.IsAlreadyExists(err) {
			return sc, err
		}
		if err := e.ensurePolicy(ctx, name); err != nil {
			return sc, fmt.Errorf("namespace %s: %w", name, err)
		}
		return sc, nil
	}
}

// RemoveScope deletes scope's namespace and everything in it. One that
// holds volumes stays with just them, marked, and goes with the last of
// them (VolumeRemove). A missing one is not an error.
func (e *Engine) RemoveScope(ctx context.Context, scope string) error {
	ns := nsName(scope)
	n, err := e.claimsIn(ctx, ns)
	if err != nil || n == 0 {
		if err != nil && !apierrors.IsNotFound(err) {
			return err
		}
		return e.deleteNamespace(ctx, ns)
	}
	all := metav1.ListOptions{LabelSelector: labelWorkload}
	bg := metav1.DeleteOptions{PropagationPolicy: ptr.To(metav1.DeletePropagationBackground)}
	var errs []error
	keep := func(err error) {
		if err != nil && !apierrors.IsNotFound(err) {
			errs = append(errs, err)
		}
	}
	deps, err := e.cs.AppsV1().Deployments(ns).List(ctx, all)
	keep(err)
	if err == nil {
		for _, d := range deps.Items {
			keep(e.cs.AppsV1().Deployments(ns).Delete(ctx, d.Name, bg))
		}
	}
	jobs, err := e.cs.BatchV1().Jobs(ns).List(ctx, all)
	keep(err)
	if err == nil {
		for _, j := range jobs.Items {
			keep(e.cs.BatchV1().Jobs(ns).Delete(ctx, j.Name, bg))
		}
	}
	svcs, err := e.cs.CoreV1().Services(ns).List(ctx, metav1.ListOptions{LabelSelector: labelManaged})
	keep(err)
	if err == nil {
		for _, s := range svcs.Items {
			keep(e.cs.CoreV1().Services(ns).Delete(ctx, s.Name, metav1.DeleteOptions{}))
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return e.markRemoved(ctx, ns, true)
}

// ListScopes maps displacer's namespaces carrying the labels to their
// displacer labels.
func (e *Engine) ListScopes(ctx context.Context, labels ...string) (map[string]map[string]string, error) {
	sel, err := selector(labels, labelManaged+"=true")
	if err != nil {
		return nil, err
	}
	list, err := e.cs.CoreV1().Namespaces().List(ctx, metav1.ListOptions{LabelSelector: sel})
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]string{}
	for _, ns := range list.Items {
		if scope := ns.Annotations[annName]; scope != "" {
			out[scope] = displacerLabels(ns.Annotations)
		}
	}
	return out, nil
}

// Join would put a workload under a name in another scope: a team's shared
// server in a member's namespace. It isn't supported on Kubernetes yet.
func (e *Engine) Join(context.Context, string, string, ...string) error {
	return fmt.Errorf("a workload in another namespace: %w", engine.ErrUnsupported)
}

// Leave does nothing, since [Engine.Join] never puts a workload anywhere.
func (e *Engine) Leave(context.Context, string, string) error { return nil }

// Members maps each pod's IP in scope to its displacer labels.
func (e *Engine) Members(ctx context.Context, scope string) (map[string]map[string]string, error) {
	pods, err := e.cs.CoreV1().Pods(nsName(scope)).List(ctx, metav1.ListOptions{LabelSelector: labelWorkload})
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]string{}
	for _, p := range pods.Items {
		if p.Status.PodIP != "" {
			out[p.Status.PodIP] = displacerLabels(p.Annotations)
		}
	}
	return out, nil
}

// StandIn runs a socat Deployment holding s.Alias, forwarding to the
// agent's listeners.
func (e *Engine) StandIn(ctx context.Context, s engine.StandIn) error {
	sc, err := e.EnsureScope(ctx, s.Scope, nil)
	if err != nil {
		return err
	}
	ports := make([]int, 0, len(s.Targets))
	for p := range s.Targets {
		ports = append(ports, p)
	}
	sort.Ints(ports)
	if _, err := e.Create(ctx, engine.Spec{
		Name: s.Name, Image: s.Image, Entrypoint: []string{"sh", "-c"},
		Cmd:    []string{engine.StandInScript(sc.TargetHost, s.Targets, s.Secret)},
		Labels: s.Labels, Scope: s.Scope, Aliases: append([]string{s.Alias}, s.Aliases...), Ports: ports,
	}); err != nil {
		return err
	}
	return e.Start(ctx, s.Name)
}

// ensureAlias points the headless Service named alias in ns at the
// workload's pod, making it if it is missing. Headless, so the name
// resolves to the pod itself with every port open, as a Docker network
// alias does, whatever ports compose lists.
func (e *Engine) ensureAlias(ctx context.Context, ns, alias, workloadHash string) error {
	if err := checkAlias(alias); err != nil {
		return err
	}
	sel := map[string]string{labelWorkload: workloadHash}
	svcs := e.cs.CoreV1().Services(ns)
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		cur, err := svcs.Get(ctx, alias, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			_, err = svcs.Create(ctx, &corev1.Service{
				ObjectMeta: metav1.ObjectMeta{Name: alias, Labels: managed()},
				Spec: corev1.ServiceSpec{Selector: sel, ClusterIP: corev1.ClusterIPNone,
					PublishNotReadyAddresses: true},
			}, metav1.CreateOptions{})
			return err
		}
		if err != nil {
			return err
		}
		cur.Spec.Selector = sel
		_, err = svcs.Update(ctx, cur, metav1.UpdateOptions{})
		return err
	})
}
