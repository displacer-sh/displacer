package kube

import (
	"context"
	"fmt"
	"slices"
	"strings"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"displacer.sh/displacer/internal/engine"
)

// A named volume is a PersistentVolumeClaim in the namespace of the
// workloads that use it: a pod can only mount a claim in its own. `down`
// keeps them (RemoveScope), as Docker keeps volumes.

const (
	labelVolume = "displacer.io/volume"  // hashOf(the volume's displacer name), on its claim
	annRemoved  = "displacer.io/removed" // on a namespace kept only for its volumes
)

// volumeOptions is how the engine makes claims and the helpers that copy
// them.
type volumeOptions struct {
	helper string
	size   resource.Quantity // a claim's size when nothing says otherwise
	class  *string
}

const gib = 1 << 30

// claimSize returns what a new claim asks for: the size the compose file names
// (Size), else room for the data being copied in (Data and half as much
// again, rounded up to a whole GiB), but never less than the default. A
// volume made empty gets the default.
func (o volumeOptions) claimSize(size, data int64) resource.Quantity {
	if size > 0 {
		return *resource.NewQuantity(size, resource.BinarySI)
	}
	if data <= 0 {
		return o.size
	}
	want := data + data/2
	want = (want + gib - 1) / gib * gib
	if want <= o.size.Value() {
		return o.size
	}
	return *resource.NewQuantity(want, resource.BinarySI)
}

// volumeOptionsOf returns o's volume settings with their defaults: the
// helper image (engine.DefaultHelperImage) and 10Gi claims.
func volumeOptionsOf(o Options) (volumeOptions, error) {
	v := volumeOptions{helper: o.HelperImage}
	if v.helper == "" {
		v.helper = engine.DefaultHelperImage
	}
	size := o.VolumeSize
	if size == "" {
		size = "10Gi"
	}
	q, err := resource.ParseQuantity(size)
	if err != nil {
		return v, fmt.Errorf("volume size %q: %w", size, err)
	}
	v.size = q
	if o.StorageClass != "" {
		v.class = &o.StorageClass
	}
	return v, nil
}

// claimName returns the claim's name for displacer volume name.
func claimName(name string) string { return objName("vol-", name, 63) }

// findClaim looks a volume's claim up in every namespace. It returns nil
// with no error when there's none.
func (e *Engine) findClaim(ctx context.Context, name string) (*corev1.PersistentVolumeClaim, error) {
	list, err := e.cs.CoreV1().PersistentVolumeClaims("").List(ctx,
		metav1.ListOptions{LabelSelector: labelVolume + "=" + hashOf(name)})
	if err != nil {
		return nil, err
	}
	for i := range list.Items {
		if list.Items[i].DeletionTimestamp == nil {
			return &list.Items[i], nil
		}
	}
	return nil, nil
}

// ensureClaim makes volume name's claim in ns, asking for size, if it has
// none. One it has keeps its size. One in another namespace is an error:
// no pod here could mount it.
func (e *Engine) ensureClaim(ctx context.Context, ns, name string, labels map[string]string, size resource.Quantity) (*corev1.PersistentVolumeClaim, error) {
	c, err := e.findClaim(ctx, name)
	if err != nil {
		return nil, err
	}
	if c != nil {
		if c.Namespace != ns {
			return nil, fmt.Errorf("volume %s is in namespace %s, not %s", name, c.Namespace, ns)
		}
		return c, nil
	}
	c = &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: claimName(name), Namespace: ns,
			Labels: withLabel(kubeLabels(labels), labelVolume, hashOf(name)), Annotations: annotate(name, labels)},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			StorageClassName: e.vol.class,
			Resources:        corev1.VolumeResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceStorage: size}},
		},
	}
	c, err = e.cs.CoreV1().PersistentVolumeClaims(ns).Create(ctx, c, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		return e.cs.CoreV1().PersistentVolumeClaims(ns).Get(ctx, claimName(name), metav1.GetOptions{})
	}
	return c, err
}

// mounts returns s's binds as pod volumes: named volumes only. Each
// volume's claim is made or grown to the size s asks for. A tmpfs volume
// (driver_opts type: tmpfs) is an in-memory emptyDir; any other driver or
// driver_opts is refused.
func (e *Engine) mounts(ctx context.Context, ns string, s engine.Spec) ([]corev1.Volume, []corev1.VolumeMount, error) {
	var vols []corev1.Volume
	var mounts []corev1.VolumeMount
	for i, b := range s.Binds {
		parts := strings.Split(b, ":")
		if len(parts) < 2 {
			return nil, nil, fmt.Errorf("%s: volume %q: want name:path", s.Name, b)
		}
		src, dst := parts[0], parts[1]
		if strings.HasPrefix(src, "/") || strings.HasPrefix(src, ".") || strings.HasPrefix(src, "~") {
			return nil, nil, fmt.Errorf("%s: bind mount %s: %w", s.Name, src, engine.ErrUnsupported)
		}
		v := fmt.Sprintf("v%d", i)
		ro := len(parts) > 2 && slices.Contains(strings.Split(parts[2], ","), "ro")
		switch o := s.VolumeOptions[src]; {
		case o.Tmpfs():
			vols = append(vols, corev1.Volume{Name: v, VolumeSource: corev1.VolumeSource{
				EmptyDir: &corev1.EmptyDirVolumeSource{Medium: corev1.StorageMediumMemory}}})
			mounts = append(mounts, corev1.VolumeMount{Name: v, MountPath: dst, ReadOnly: ro})
			continue
		case o.Driver != "" || len(o.DriverOpts) > 0:
			return nil, nil, fmt.Errorf("%s: volume %s's driver and driver_opts: %w", s.Name, src, engine.ErrUnsupported)
		}
		labels := map[string]string{}
		for _, k := range []string{"io.displacer.project", "io.displacer.node", "io.displacer.owner"} {
			if v, ok := s.Labels[k]; ok {
				labels[k] = v
			}
		}
		c, err := e.ensureClaim(ctx, ns, src, labels, e.vol.claimSize(s.VolumeRequests[src], 0))
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", s.Name, err)
		}
		if err := e.growClaim(ctx, c, src, s.VolumeRequests[src]); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", s.Name, err)
		}
		vols = append(vols, corev1.Volume{Name: v, VolumeSource: corev1.VolumeSource{
			PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: c.Name}}})
		mounts = append(mounts, corev1.VolumeMount{Name: v, MountPath: dst, ReadOnly: ro})
	}
	return vols, mounts, nil
}

// VolumeNames returns every displacer volume in the cluster.
func (e *Engine) VolumeNames(ctx context.Context) ([]string, error) {
	list, err := e.cs.CoreV1().PersistentVolumeClaims("").List(ctx, metav1.ListOptions{LabelSelector: labelVolume})
	if err != nil {
		return nil, err
	}
	var out []string
	for _, c := range list.Items {
		if n := c.Annotations[annName]; n != "" && c.DeletionTimestamp == nil {
			out = append(out, n)
		}
	}
	return out, nil
}

// VolumeSizes reports no sizes: [Engine.VolumeInspect] measures each
// volume instead.
func (e *Engine) VolumeSizes(context.Context) (map[string]int64, error) {
	return map[string]int64{}, nil
}

// VolumeExists reports whether volume name has a claim.
func (e *Engine) VolumeExists(ctx context.Context, name string) (bool, error) {
	c, err := e.findClaim(ctx, name)
	return c != nil, err
}

// VolumeRemove deletes a volume's claim, and its namespace when `down`
// kept it only for its volumes and this was the last.
func (e *Engine) VolumeRemove(ctx context.Context, name string) error {
	c, err := e.findClaim(ctx, name)
	if err != nil || c == nil {
		return err
	}
	if err := e.removeSourceHelpers(ctx, c.Namespace, name); err != nil {
		return err
	}
	err = e.cs.CoreV1().PersistentVolumeClaims(c.Namespace).Delete(ctx, c.Name, metav1.DeleteOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	ns, err := e.cs.CoreV1().Namespaces().Get(ctx, c.Namespace, metav1.GetOptions{})
	if err != nil || ns.Annotations[annRemoved] != "true" {
		return nil
	}
	if left, err := e.claimsIn(ctx, c.Namespace); err != nil || left > 0 {
		return err
	}
	return e.deleteNamespace(ctx, c.Namespace)
}

// claimsIn counts the displacer volumes in ns that aren't being deleted.
func (e *Engine) claimsIn(ctx context.Context, ns string) (int, error) {
	list, err := e.cs.CoreV1().PersistentVolumeClaims(ns).List(ctx, metav1.ListOptions{LabelSelector: labelVolume})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, c := range list.Items {
		if c.DeletionTimestamp == nil {
			n++
		}
	}
	return n, nil
}

// markRemoved sets or clears a namespace's annRemoved.
func (e *Engine) markRemoved(ctx context.Context, ns string, removed bool) error {
	patch := `{"metadata":{"annotations":{"` + annRemoved + `":null}}}`
	if removed {
		patch = `{"metadata":{"annotations":{"` + annRemoved + `":"true"}}}`
	}
	_, err := e.cs.CoreV1().Namespaces().Patch(ctx, ns, types.MergePatchType, []byte(patch), metav1.PatchOptions{})
	return err
}

// deleteNamespace deletes ns. A missing one is not an error.
func (e *Engine) deleteNamespace(ctx context.Context, ns string) error {
	err := e.cs.CoreV1().Namespaces().Delete(ctx, ns, metav1.DeleteOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	return err
}
