package kube

import (
	"context"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"displacer.sh/displacer/internal/engine"
)

func TestEngine_Create_VolumeSizeUp_GrowsClaimIfClassAllows(t *testing.T) {
	t.Parallel()
	yes, no := true, false
	tests := []struct {
		name    string
		class   string
		expand  *bool
		want    int64  // the size the spec names now
		size    string // the claim's request after
		errPart string // "" for no error
	}{
		{"grows", "fast", &yes, 5 << 30, "5Gi", ""},
		{"same size", "fast", &yes, 2 << 30, "2Gi", ""},
		{"smaller stays", "fast", &yes, 1 << 30, "2Gi", ""},
		{"none named", "fast", &yes, 0, "2Gi", ""},
		{"class can't grow", "slow", &no, 5 << 30, "2Gi", "can't grow claims"},
		{"class unset", "slow", nil, 5 << 30, "2Gi", "can't grow claims"},
		{"no class", "", nil, 5 << 30, "2Gi", "no storage class"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			e, cs := newTest()
			if tt.class != "" {
				sc := &storagev1.StorageClass{ObjectMeta: metav1.ObjectMeta{Name: tt.class}, Provisioner: "x", AllowVolumeExpansion: tt.expand}
				if _, err := cs.StorageV1().StorageClasses().Create(ctx, sc, metav1.CreateOptions{}); err != nil {
					t.Fatal(err)
				}
				e.vol.class = &tt.class
			}
			spec := engine.Spec{Name: "dx_demo.db", Image: "postgres", Scope: "dx_demo", Binds: []string{"dbdata:/data"},
				VolumeRequests: map[string]int64{"dbdata": 2 << 30}}
			id, err := e.Create(ctx, spec)
			if err != nil {
				t.Fatal(err)
			}
			if err := e.Remove(ctx, id); err != nil { // as the node does before it runs a service again
				t.Fatal(err)
			}
			spec.VolumeRequests["dbdata"] = tt.want
			_, err = e.Create(ctx, spec)
			if tt.errPart == "" && err != nil || tt.errPart != "" && (err == nil || !strings.Contains(err.Error(), tt.errPart)) {
				t.Fatalf("err = %v, want %q", err, tt.errPart)
			}
			c, err := e.findClaim(ctx, "dbdata")
			if err != nil || c == nil {
				t.Fatalf("claim: %v", err)
			}
			got := c.Spec.Resources.Requests[corev1.ResourceStorage]
			if want := resource.MustParse(tt.size); got.Cmp(want) != 0 {
				t.Errorf("claim asks for %s, want %s", &got, tt.size)
			}
		})
	}
}
