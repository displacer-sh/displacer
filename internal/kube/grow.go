package kube

import (
	"context"
	"encoding/json"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// Growing claims. A claim keeps the size it was made with, but a volume's
// x-displacer.size can go up later. A changed size changes the service's
// spec, so `up` runs the service again, and its claim is grown as it's
// mounted (Engine.mounts). Kubernetes grows a claim only if its storage class
// sets allowVolumeExpansion, and never shrinks one: a smaller size leaves
// the claim as it is. The workload's pod is replaced anyway, and the new
// pod's mount takes the grown filesystem where the driver needs that.

// growClaim raises c's request to want bytes, if want is more. name is
// the volume's displacer name, for messages.
func (e *Engine) growClaim(ctx context.Context, c *corev1.PersistentVolumeClaim, name string, want int64) error {
	if want <= 0 {
		return nil
	}
	have := c.Spec.Resources.Requests[corev1.ResourceStorage]
	q := resource.NewQuantity(want, resource.BinarySI)
	if have.Cmp(*q) >= 0 {
		return nil
	}
	class := ""
	if c.Spec.StorageClassName != nil {
		class = *c.Spec.StorageClassName
	}
	if class == "" {
		return fmt.Errorf("volume %s asks for %s, more than its claim's %s, and the claim has no storage class to grow it; "+
			"shift the service to another machine and back to make a new claim", name, q, &have)
	}
	sc, err := e.cs.StorageV1().StorageClasses().Get(ctx, class, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("volume %s: storage class %s: %w", name, class, err)
	}
	if sc.AllowVolumeExpansion == nil || !*sc.AllowVolumeExpansion {
		return fmt.Errorf("volume %s asks for %s, more than its claim's %s, and storage class %s can't grow claims; "+
			"set allowVolumeExpansion on the class, or shift the service to another machine and back to make a new claim",
			name, q, &have, class)
	}
	patch, err := json.Marshal(map[string]any{"spec": map[string]any{"resources": map[string]any{
		"requests": map[string]string{string(corev1.ResourceStorage): q.String()}}}})
	if err != nil {
		return err
	}
	grown, err := e.cs.CoreV1().PersistentVolumeClaims(c.Namespace).Patch(ctx, c.Name, types.MergePatchType, patch, metav1.PatchOptions{})
	if err != nil {
		return fmt.Errorf("volume %s: growing its claim to %s: %w", name, q, err)
	}
	*c = *grown
	return nil
}
