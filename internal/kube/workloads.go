package kube

import (
	"context"
	"fmt"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"

	"displacer.sh/displacer/internal/engine"
)

// removeWait bounds waiting for a removed workload's object to go, so one
// of the same name can be made right after (a service replaced).
const removeWait = time.Minute

// Create makes s's Deployment (no replicas) or suspended Job, and points
// its aliases' Services at it. The workload's ID is its displacer name. A
// built image runs by digest, with the login of the registry it was pushed
// to: the engine's own or the team's.
func (e *Engine) Create(ctx context.Context, s engine.Spec) (string, error) {
	ns := nsName(s.Scope)
	if len(s.Files) > 0 {
		return "", fmt.Errorf("%s: file secrets: %w", s.Name, engine.ErrUnsupported)
	}
	if err := e.checkImage(s); err != nil {
		return "", err
	}
	if s.Built {
		img, login, err := e.builtImage(ctx, s.Image, s.BuildRegistry, s.PullAuth)
		if err != nil {
			return "", fmt.Errorf("%s: %w", s.Name, err)
		}
		s.Image, s.PullAuth = img, login
	}
	pod, err := podSpec(s)
	if err != nil {
		return "", err
	}
	vols, mounts, err := e.mounts(ctx, ns, s)
	if err != nil {
		return "", err
	}
	pod.Volumes = append(pod.Volumes, vols...)
	pod.Containers[0].VolumeMounts = append(pod.Containers[0].VolumeMounts, mounts...)
	if secret, err := e.pullSecret(ctx, ns, s.Image, s.PullAuth); err != nil {
		return "", fmt.Errorf("%s: %w", s.Name, err)
	} else if secret != "" {
		pod.ImagePullSecrets = []corev1.LocalObjectReference{{Name: secret}}
	}
	h := hashOf(s.Name)
	labels := withLabel(kubeLabels(s.Labels), labelWorkload, h)
	e.sourceInit(&pod, labels, s)
	meta := metav1.ObjectMeta{Name: workloadName(s.Name), Namespace: ns,
		Labels: labels, Annotations: annotate(s.Name, s.Labels)}
	tmpl := corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: meta.Labels, Annotations: meta.Annotations}, Spec: pod}
	if s.Job {
		tmpl.Spec.RestartPolicy = corev1.RestartPolicyNever
		_, err = e.cs.BatchV1().Jobs(ns).Create(ctx, &batchv1.Job{ObjectMeta: meta, Spec: batchv1.JobSpec{
			Suspend: ptr.To(true), BackoffLimit: ptr.To[int32](0), Template: tmpl}}, metav1.CreateOptions{})
	} else {
		_, err = e.cs.AppsV1().Deployments(ns).Create(ctx, &appsv1.Deployment{ObjectMeta: meta, Spec: appsv1.DeploymentSpec{
			Replicas: ptr.To[int32](0), Strategy: appsv1.DeploymentStrategy{Type: appsv1.RecreateDeploymentStrategyType},
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{labelWorkload: h}}, Template: tmpl}}, metav1.CreateOptions{})
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w", s.Name, err)
	}
	for _, a := range s.Aliases {
		if err := e.ensureAlias(ctx, ns, a, h); err != nil {
			return "", fmt.Errorf("%s: %w", s.Name, err)
		}
	}
	return s.Name, nil
}

// withLabel sets k to v in l and returns l.
func withLabel(l map[string]string, k, v string) map[string]string {
	l[k] = v
	return l
}

// object is a workload's Deployment or Job, found by its displacer name.
type object struct {
	ns     string
	dep    *appsv1.Deployment
	job    *batchv1.Job
	labels map[string]string
	ann    map[string]string
}

// find looks a workload up in every namespace by its name's hash label.
func (e *Engine) find(ctx context.Context, name string) (object, error) {
	sel := labelWorkload + "=" + hashOf(name)
	deps, err := e.cs.AppsV1().Deployments("").List(ctx, metav1.ListOptions{LabelSelector: sel})
	if err != nil {
		return object{}, err
	}
	if len(deps.Items) > 0 {
		d := &deps.Items[0]
		return object{ns: d.Namespace, dep: d, labels: d.Labels, ann: d.Annotations}, nil
	}
	jobs, err := e.cs.BatchV1().Jobs("").List(ctx, metav1.ListOptions{LabelSelector: sel})
	if err != nil {
		return object{}, err
	}
	if len(jobs.Items) > 0 {
		j := &jobs.Items[0]
		return object{ns: j.Namespace, job: j, labels: j.Labels, ann: j.Annotations}, nil
	}
	return object{}, fmt.Errorf("workload %s: %w", name, engine.ErrNotFound)
}

// Start runs a workload: one replica, or the Job unsuspended.
func (e *Engine) Start(ctx context.Context, id string) error {
	return e.scale(ctx, id, 1)
}

// Stop scales a workload to zero (a Job is suspended), keeping it.
func (e *Engine) Stop(ctx context.Context, id string, _ time.Duration) error {
	return e.scale(ctx, id, 0)
}

// scale sets a Deployment's replicas to n, or suspends a Job for 0 and
// resumes it otherwise. It patches rather than updates, since the
// controllers change these objects too.
func (e *Engine) scale(ctx context.Context, id string, n int32) error {
	o, err := e.find(ctx, id)
	if err != nil {
		return err
	}
	if o.job != nil {
		patch := fmt.Sprintf(`{"spec":{"suspend":%t}}`, n == 0)
		_, err = e.cs.BatchV1().Jobs(o.ns).Patch(ctx, o.job.Name, types.MergePatchType, []byte(patch), metav1.PatchOptions{})
		return err
	}
	patch := fmt.Sprintf(`{"spec":{"replicas":%d}}`, n)
	_, err = e.cs.AppsV1().Deployments(o.ns).Patch(ctx, o.dep.Name, types.MergePatchType, []byte(patch), metav1.PatchOptions{})
	return err
}

// Remove deletes a workload and its pods, and waits for its object to go.
// Its alias Services stay, pointing at nothing until the next workload
// with the name claims them.
func (e *Engine) Remove(ctx context.Context, id string) error {
	o, err := e.find(ctx, id)
	if err != nil {
		if apierrors.IsNotFound(err) || isNotFound(err) {
			return nil
		}
		return err
	}
	fg := metav1.DeleteOptions{PropagationPolicy: ptr.To(metav1.DeletePropagationForeground)}
	name := workloadName(id)
	if o.job != nil {
		err = e.cs.BatchV1().Jobs(o.ns).Delete(ctx, name, fg)
	} else {
		err = e.cs.AppsV1().Deployments(o.ns).Delete(ctx, name, fg)
	}
	if err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	deadline := time.Now().Add(removeWait)
	for time.Now().Before(deadline) {
		if _, err := e.find(ctx, id); isNotFound(err) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
	return fmt.Errorf("%s is still being deleted", id)
}

// isNotFound reports whether err is, or carries the text of,
// engine.ErrNotFound.
func isNotFound(err error) bool {
	return err != nil && strings.Contains(err.Error(), engine.ErrNotFound.Error())
}

// Inspect returns a workload with its pod's state.
func (e *Engine) Inspect(ctx context.Context, id string) (engine.Workload, error) {
	o, err := e.find(ctx, id)
	if err != nil {
		return engine.Workload{}, err
	}
	pods, err := e.cs.CoreV1().Pods(o.ns).List(ctx, metav1.ListOptions{LabelSelector: labelWorkload + "=" + o.labels[labelWorkload]})
	if err != nil {
		return engine.Workload{}, err
	}
	return workloadOf(o, pods.Items, time.Now()), nil
}

// List returns every workload carrying the labels, in every namespace.
func (e *Engine) List(ctx context.Context, labels ...string) ([]engine.Workload, error) {
	sel, err := selector(labels, labelWorkload)
	if err != nil {
		return nil, err
	}
	opts := metav1.ListOptions{LabelSelector: sel}
	deps, err := e.cs.AppsV1().Deployments("").List(ctx, opts)
	if err != nil {
		return nil, err
	}
	jobs, err := e.cs.BatchV1().Jobs("").List(ctx, opts)
	if err != nil {
		return nil, err
	}
	pods, err := e.cs.CoreV1().Pods("").List(ctx, opts)
	if err != nil {
		return nil, err
	}
	byHash := map[string][]corev1.Pod{}
	for _, p := range pods.Items {
		byHash[p.Labels[labelWorkload]] = append(byHash[p.Labels[labelWorkload]], p)
	}
	now := time.Now()
	var out []engine.Workload
	for i := range deps.Items {
		d := &deps.Items[i]
		out = append(out, workloadOf(object{ns: d.Namespace, dep: d, labels: d.Labels, ann: d.Annotations}, byHash[d.Labels[labelWorkload]], now))
	}
	for i := range jobs.Items {
		j := &jobs.Items[i]
		out = append(out, workloadOf(object{ns: j.Namespace, job: j, labels: j.Labels, ann: j.Annotations}, byHash[j.Labels[labelWorkload]], now))
	}
	return out, nil
}

// Running maps the running pods' UIDs to their displacer names.
func (e *Engine) Running(ctx context.Context) (map[string]string, error) {
	pods, err := e.cs.CoreV1().Pods("").List(ctx, metav1.ListOptions{LabelSelector: labelWorkload,
		FieldSelector: "status.phase=Running"})
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, p := range pods.Items {
		out[string(p.UID)] = p.Annotations[annName]
	}
	return out, nil
}
