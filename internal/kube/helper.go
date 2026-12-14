package kube

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"displacer.sh/displacer/internal/engine"
)

// A helper is a pod with one volume's claim mounted at /v that the agent
// runs tar in, the way Docker's archive API reads a helper container. It
// sleeps an hour at most, in case the agent dies before deleting it.

const (
	// helperWait bounds waiting for a helper pod to run.
	helperWait = 3 * time.Minute
	helperRole = "volume-helper"
	labelRole  = "displacer.io/role"
)

// tarOut writes /v as an archive under "v/". A filesystem's own
// lost+found is left out: it isn't the volume's data, and an image that
// initializes an empty directory (postgres) refuses one holding it.
const tarOut = `echo v/lost+found > /tmp/x; exec tar -C / -cf - -X /tmp/x v`

// helper starts a helper pod for c and waits for it to run. stop deletes it.
func (e *Engine) helper(ctx context.Context, c *corev1.PersistentVolumeClaim) (pod string, stop func(), err error) {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	name := "displacer-helper-" + hex.EncodeToString(b)
	p := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: c.Namespace,
			Labels: map[string]string{labelRole: helperRole, labelVolume: c.Labels[labelVolume], engine.LabelSchema: strconv.Itoa(engine.SchemaVersion)}},
		Spec: corev1.PodSpec{
			RestartPolicy:                 corev1.RestartPolicyNever,
			TerminationGracePeriodSeconds: ptr.To[int64](0),
			Containers: []corev1.Container{{Name: mainContainer, Image: e.vol.helper,
				ImagePullPolicy: corev1.PullIfNotPresent,
				Command:         []string{"sh", "-c", "sleep 3600"},
				VolumeMounts:    []corev1.VolumeMount{{Name: "v", MountPath: "/" + engine.VolumeRoot}}}},
			Volumes: []corev1.Volume{{Name: "v", VolumeSource: corev1.VolumeSource{
				PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: c.Name}}}},
		},
	}
	pods := e.cs.CoreV1().Pods(c.Namespace)
	if _, err := pods.Create(ctx, p, metav1.CreateOptions{}); err != nil {
		return "", nil, err
	}
	stop = func() {
		_ = pods.Delete(context.WithoutCancel(ctx), name, metav1.DeleteOptions{GracePeriodSeconds: ptr.To[int64](0)})
	}
	if err := e.waitRunning(ctx, c.Namespace, name); err != nil {
		stop()
		return "", nil, fmt.Errorf("volume helper for %s: %w", c.Annotations[annName], err)
	}
	return name, stop, nil
}

// waitRunning waits for a pod to run, giving up on one that can't.
func (e *Engine) waitRunning(ctx context.Context, ns, name string) error {
	deadline := time.Now().Add(helperWait)
	last := "Pending"
	for time.Now().Before(deadline) {
		p, err := e.cs.CoreV1().Pods(ns).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		switch p.Status.Phase {
		case corev1.PodRunning:
			return nil
		case corev1.PodFailed, corev1.PodSucceeded:
			return fmt.Errorf("pod %s ended: %s", name, p.Status.Message)
		}
		last = pending(p, nil)
		for _, cs := range p.Status.ContainerStatuses {
			if w := cs.State.Waiting; w != nil && w.Reason != "" && w.Reason != "ContainerCreating" {
				last = pending(p, &cs)
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	return fmt.Errorf("pod %s didn't start in %s: %s", name, helperWait, last)
}

// helperExec runs a shell script in a helper.
func (e *Engine) helperExec(ctx context.Context, ns, pod, script string, stdin io.Reader, stdout io.Writer) error {
	var errOut bytes.Buffer
	err := e.execPod(ctx, ns, pod, []string{"sh", "-c", script}, stdin, stdout, &errOut)
	if err != nil && errOut.Len() > 0 {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(errOut.String()))
	}
	return err
}

// VolumeInspect reports whether a volume exists, whether it is empty and
// its size, measured by du in a helper.
func (e *Engine) VolumeInspect(ctx context.Context, name string) (engine.VolumeState, error) {
	st := engine.VolumeState{Size: -1}
	c, err := e.findClaim(ctx, name)
	if err != nil || c == nil {
		return st, err
	}
	st.Exists = true
	pod, stop, err := e.helper(ctx, c)
	if err != nil {
		return st, err
	}
	defer stop()
	var out bytes.Buffer
	if err := e.helperExec(ctx, c.Namespace, pod,
		`ls -A /v | grep -vx lost+found | head -n 1; echo ==; du -sk /v | cut -f1`, nil, &out); err != nil {
		return st, err
	}
	first, size, _ := strings.Cut(out.String(), "==\n")
	st.Empty = strings.TrimSpace(first) == ""
	if kb, err := strconv.ParseInt(strings.TrimSpace(size), 10, 64); err == nil && !st.Empty {
		st.Size = kb * 1024
	} else if st.Empty {
		st.Size = 0
	}
	return st, nil
}

// VolumeExport streams a volume as a tar archive whose entries are under
// "v/". Closing the reader stops the copy and deletes the helper.
func (e *Engine) VolumeExport(ctx context.Context, name string) (io.ReadCloser, error) {
	c, err := e.findClaim(ctx, name)
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, fmt.Errorf("volume %s: %w", name, engine.ErrNotFound)
	}
	pod, stop, err := e.helper(ctx, c)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	pr, pw := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = pw.CloseWithError(e.helperExec(ctx, c.Namespace, pod, tarOut, nil, pw))
	}()
	return &exportReader{PipeReader: pr, close: func() {
		cancel()
		<-done
		stop()
	}}, nil
}

// exportReader is a volume export's stream. Closing it stops the copy,
// waits for it and deletes the helper.
type exportReader struct {
	*io.PipeReader
	close func()
}

// Close closes the stream, then stops the copy and deletes the helper.
func (r *exportReader) Close() error {
	err := r.PipeReader.Close()
	r.close()
	return err
}

// VolumeImport makes a volume's claim in scope's namespace and fills it
// from an archive made by VolumeExport (any engine's), checked entry by
// entry on the way. It refuses a volume that already holds data. A new
// claim is sized by claimSize: room for the data unless v names a size,
// and one too small for what the source measured is refused up front.
func (e *Engine) VolumeImport(ctx context.Context, scope, name string, v engine.NewVolume, r io.Reader) (int64, error) {
	if v.Size > 0 && v.Data > v.Size {
		return 0, fmt.Errorf("volume %s holds %s, more than its x-displacer.size of %s",
			name, resource.NewQuantity(v.Data, resource.BinarySI), resource.NewQuantity(v.Size, resource.BinarySI))
	}
	st, err := e.VolumeInspect(ctx, name)
	if err != nil {
		return 0, err
	}
	if st.Exists && !st.Empty {
		return 0, fmt.Errorf("volume %s already holds data", name)
	}
	if _, err := e.EnsureScope(ctx, scope, nil); err != nil {
		return 0, err
	}
	c, err := e.ensureClaim(ctx, nsName(scope), name, v.Labels, e.vol.claimSize(v.Size, v.Data))
	if err != nil {
		return 0, err
	}
	pod, stop, err := e.helper(ctx, c)
	if err != nil {
		return 0, err
	}
	defer stop()
	cr := &engine.CountReader{R: r}
	pr, pw := io.Pipe()
	checked := make(chan error, 1)
	go func() {
		err := engine.CheckVolumeArchive(tar.NewReader(cr), tar.NewWriter(pw))
		_ = pw.CloseWithError(err)
		checked <- err
	}()
	// CheckVolumeArchive drops owner names, so tar sets owners from the
	// numbers: the helper image's postgres user isn't Debian's.
	err = e.helperExec(ctx, c.Namespace, pod, `exec tar -C / -xpf -`, pr, io.Discard)
	_ = pr.CloseWithError(engine.ErrArchiveStopped)
	if cerr := <-checked; cerr != nil && !errors.Is(cerr, engine.ErrArchiveStopped) {
		return cr.N, cerr
	}
	return cr.N, err
}
