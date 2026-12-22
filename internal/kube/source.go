package kube

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/sourcefs"
)

// A synced source's copy is a claim like any volume's. A source helper pod
// mounts it at /v and runs displacer-source's idle, and the agent runs
// its actions there with exec. The claim is ReadWriteOnce, so the helper
// and the service's pod must share a node: each carries the copy's label
// and requires a pod with it on its node, which the first of them meets by
// matching itself.
//
// The service's pod gives the copy to the user it runs as each time it
// starts: init containers copy displacer-source out of the helper image,
// run it from the service's image as the service's user to learn that
// user, and give the copy to it as root from the helper image. That needs
// no look into the image, so it holds for a built image and a user known
// only by name.

const (
	sourceRole = "source-helper"
	// sourceBin is the pod volume that carries displacer-source and the
	// service's uid and gid between a service pod's init containers.
	sourceBin = "dx-source"
)

var _ engine.SourceHelpers = (*Engine)(nil)

// sourceLabel is the label a copy's helper and its service's pods carry.
func sourceLabel(volume string) string { return "displacer.io/src-" + hashOf(volume) }

// SourceExec runs args in volume's source helper pod, starting one if none
// runs.
// The helper it found last is tried first: finding one takes several API
// calls, more than the exec. When that helper is gone, before any input
// was read, it finds or starts one and tries again.
func (e *Engine) SourceExec(ctx context.Context, scope, volume string, labels map[string]string, args []string, stdin io.Reader, stdout io.Writer) error {
	if at, ok := e.srcPods.Load(volume); ok {
		h := at.(sourcePod)
		in := &countingReader{r: stdin}
		err := e.sourceRun(ctx, h, args, in, stdout)
		if err == nil || in.n > 0 || !isNotFound(err) && !strings.Contains(err.Error(), "not running") {
			return err
		}
		e.srcPods.Delete(volume)
	}
	ns, pod, err := e.sourceHelper(ctx, scope, volume, labels)
	if err != nil {
		return err
	}
	h := sourcePod{ns: ns, pod: pod}
	e.srcPods.Store(volume, h)
	return e.sourceRun(ctx, h, args, stdin, stdout)
}

// sourcePod is a running source helper.
type sourcePod struct{ ns, pod string }

func (e *Engine) sourceRun(ctx context.Context, h sourcePod, args []string, stdin io.Reader, stdout io.Writer) error {
	var errOut bytes.Buffer
	err := e.execIn(ctx, h.ns, h.pod, mainContainer, args, stdin, stdout, &errOut)
	if err != nil && errOut.Len() > 0 {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(errOut.String()))
	}
	return err
}

// countingReader counts what's read through it, so a failed exec that
// read none of its input can be tried again.
type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	if c.r == nil {
		return 0, io.EOF
	}
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// OwnSource does nothing: a service's pod gives its copies to its user
// as it starts (sourceInit).
func (e *Engine) OwnSource(context.Context, string, string, map[string]string, string, string) error {
	return nil
}

// sourceHelper is the namespace and name of volume's running source
// helper, started if none runs. It makes the volume's claim, with labels,
// if it isn't there.
func (e *Engine) sourceHelper(ctx context.Context, scope, volume string, labels map[string]string) (string, string, error) {
	if _, err := e.EnsureScope(ctx, scope, nil); err != nil {
		return "", "", err
	}
	ns := nsName(scope)
	c, err := e.ensureClaim(ctx, ns, volume, labels, e.vol.claimSize(0, 0))
	if err != nil {
		return "", "", err
	}
	pods := e.cs.CoreV1().Pods(ns)
	list, err := pods.List(ctx, metav1.ListOptions{LabelSelector: labelRole + "=" + sourceRole + "," + labelVolume + "=" + hashOf(volume)})
	if err != nil {
		return "", "", err
	}
	for _, p := range list.Items {
		if p.Status.Phase == corev1.PodRunning && p.DeletionTimestamp == nil {
			return ns, p.Name, nil
		}
		if p.DeletionTimestamp == nil {
			_ = pods.Delete(ctx, p.Name, metav1.DeleteOptions{GracePeriodSeconds: ptr.To[int64](0)})
		}
	}
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	name := "displacer-source-" + hex.EncodeToString(b)
	p := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns, Labels: map[string]string{
			labelRole: sourceRole, labelVolume: hashOf(volume), sourceLabel(volume): "true",
			engine.LabelSchema: strconv.Itoa(engine.SchemaVersion)}},
		Spec: corev1.PodSpec{
			RestartPolicy:                 corev1.RestartPolicyNever,
			TerminationGracePeriodSeconds: ptr.To[int64](0),
			Affinity:                      sourceAffinity(nil, []string{volume}),
			Containers: []corev1.Container{{Name: mainContainer, Image: e.vol.helper,
				ImagePullPolicy: corev1.PullIfNotPresent,
				Command:         sourcefs.Args(engine.SourceRoot, "idle", strconv.Itoa(engine.SourceIdleMinutes)),
				VolumeMounts:    []corev1.VolumeMount{{Name: "v", MountPath: engine.SourceRoot}}}},
			Volumes: []corev1.Volume{{Name: "v", VolumeSource: corev1.VolumeSource{
				PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: c.Name}}}},
		},
	}
	if _, err := pods.Create(ctx, p, metav1.CreateOptions{}); err != nil {
		return "", "", err
	}
	if err := e.waitRunning(ctx, ns, name); err != nil {
		_ = pods.Delete(context.WithoutCancel(ctx), name, metav1.DeleteOptions{GracePeriodSeconds: ptr.To[int64](0)})
		return "", "", fmt.Errorf("source helper for %s: %w", volume, err)
	}
	return ns, name, nil
}

// sourceAffinity adds to a a required affinity, on one node, with the
// pods that carry each volume's sourceLabel.
func sourceAffinity(a *corev1.Affinity, volumes []string) *corev1.Affinity {
	if a == nil {
		a = &corev1.Affinity{}
	}
	if a.PodAffinity == nil {
		a.PodAffinity = &corev1.PodAffinity{}
	}
	for _, v := range volumes {
		a.PodAffinity.RequiredDuringSchedulingIgnoredDuringExecution = append(
			a.PodAffinity.RequiredDuringSchedulingIgnoredDuringExecution, corev1.PodAffinityTerm{
				LabelSelector: &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{
					{Key: sourceLabel(v), Operator: metav1.LabelSelectorOpExists}}},
				TopologyKey: "kubernetes.io/hostname",
			})
	}
	return a
}

// sourceInit makes pod, s's, give its synced sources to the user its main
// container runs as when it starts, and keeps it on its copies' node.
// labels are the pod's, which get each copy's label.
func (e *Engine) sourceInit(pod *corev1.PodSpec, labels map[string]string, s engine.Spec) {
	if len(s.Sources) == 0 {
		return
	}
	main := pod.Containers[0]
	bin := corev1.VolumeMount{Name: sourceBin, MountPath: "/" + sourceBin}
	owner := "/" + sourceBin + "/owner"
	pod.Volumes = append(pod.Volumes, corev1.Volume{Name: sourceBin,
		VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}})
	root := &corev1.SecurityContext{RunAsUser: ptr.To[int64](0), RunAsGroup: ptr.To[int64](0)}
	pod.InitContainers = append(pod.InitContainers,
		corev1.Container{Name: "dx-source-bin", Image: e.vol.helper, ImagePullPolicy: corev1.PullIfNotPresent,
			Command: []string{"cp", "/usr/local/bin/" + sourcefs.Program, "/" + sourceBin + "/"}, SecurityContext: root,
			VolumeMounts: []corev1.VolumeMount{bin}},
		corev1.Container{Name: "dx-source-whoami", Image: main.Image, ImagePullPolicy: main.ImagePullPolicy,
			Command:         []string{"/" + sourceBin + "/" + sourcefs.Program, "whoami", owner},
			SecurityContext: main.SecurityContext, VolumeMounts: []corev1.VolumeMount{bin}})
	for i, b := range s.Binds {
		src, _, _ := strings.Cut(b, ":")
		if !slices.Contains(s.Sources, src) {
			continue
		}
		at := "/src"
		pod.InitContainers = append(pod.InitContainers, corev1.Container{
			Name: "dx-source-own-" + strconv.Itoa(i), Image: e.vol.helper, ImagePullPolicy: corev1.PullIfNotPresent,
			Command: sourcefs.Args(at, "own-from", owner), SecurityContext: root,
			VolumeMounts: []corev1.VolumeMount{bin, {Name: fmt.Sprintf("v%d", i), MountPath: at}}})
		labels[sourceLabel(src)] = "true"
	}
	pod.Affinity = sourceAffinity(pod.Affinity, s.Sources)
}

// removeSourceHelpers deletes volume's source helpers, so its claim can go.
func (e *Engine) removeSourceHelpers(ctx context.Context, ns, volume string) error {
	return e.cs.CoreV1().Pods(ns).DeleteCollection(ctx, metav1.DeleteOptions{GracePeriodSeconds: ptr.To[int64](0)},
		metav1.ListOptions{LabelSelector: labelRole + "=" + sourceRole + "," + labelVolume + "=" + hashOf(volume)})
}
