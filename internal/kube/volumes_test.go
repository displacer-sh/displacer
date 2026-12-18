package kube

import (
	"context"
	"errors"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"displacer.sh/displacer/internal/engine"
)

func TestEngine_Create_NamedVolume_ClaimMounted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e, cs := newTest()
	spec := engine.Spec{Name: "dx_demo.db", Image: "postgres", Scope: "dx_demo", Aliases: []string{"db"},
		Binds:  []string{"dx_demo_dbdata:/var/lib/postgresql/data", "dx_demo_conf:/etc/conf:ro"},
		Labels: map[string]string{"io.displacer.project": "demo", "io.displacer.service": "db"}}
	if _, err := e.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	ns := nsName("dx_demo")
	d, err := cs.AppsV1().Deployments(ns).Get(ctx, workloadName(spec.Name), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pod := d.Spec.Template.Spec
	if len(pod.Volumes) != 2 || pod.Volumes[0].PersistentVolumeClaim.ClaimName != claimName("dx_demo_dbdata") {
		t.Fatalf("volumes = %+v", pod.Volumes)
	}
	m := pod.Containers[0].VolumeMounts
	if m[0].MountPath != "/var/lib/postgresql/data" || m[0].ReadOnly || !m[1].ReadOnly {
		t.Errorf("mounts = %+v", m)
	}
	c, err := cs.CoreV1().PersistentVolumeClaims(ns).Get(ctx, claimName("dx_demo_dbdata"), metav1.GetOptions{})
	if err != nil || c.Labels["io.displacer.project"] != "demo" || c.Labels["io.displacer.service"] != "" {
		t.Fatalf("claim = %+v, %v", c, err)
	}
	if names, _ := e.VolumeNames(ctx); len(names) != 2 {
		t.Errorf("names = %v", names)
	}
	if ok, _ := e.VolumeExists(ctx, "dx_demo_dbdata"); !ok {
		t.Error("volume not found")
	}

	// The same volume used from another namespace is refused.
	spec.Name, spec.Scope = "dx_other.db", "dx_other"
	if _, err := e.Create(ctx, spec); err == nil {
		t.Error("claim in another namespace accepted")
	}
}

func TestEngine_Create_BindMount_Refused(t *testing.T) {
	t.Parallel()
	e, _ := newTest()
	for _, b := range []string{"/src:/app", "./src:/app"} {
		if _, err := e.Create(context.Background(), engine.Spec{Name: "a", Image: "x", Scope: "s", Binds: []string{b}}); err == nil {
			t.Errorf("%s accepted", b)
		}
	}
}

func TestEngine_Create_VolumeOptions_TmpfsInMemoryElseRefused(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		opts    engine.VolumeOptions
		wantErr bool
		want    func(corev1.Volume) bool
	}{
		{"tmpfs", engine.VolumeOptions{DriverOpts: map[string]string{"type": "tmpfs", "device": "tmpfs"}}, false,
			func(v corev1.Volume) bool {
				return v.EmptyDir != nil && v.EmptyDir.Medium == corev1.StorageMediumMemory
			}},
		{"labels only", engine.VolumeOptions{Labels: map[string]string{"team": "a"}}, false,
			func(v corev1.Volume) bool { return v.PersistentVolumeClaim != nil }},
		{"nfs", engine.VolumeOptions{DriverOpts: map[string]string{"type": "nfs", "o": "addr=10.0.0.2", "device": ":/export"}}, true, nil},
		{"plugin", engine.VolumeOptions{Driver: "rexray/ebs"}, true, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			e, cs := newTest()
			spec := engine.Spec{Name: "dx_demo.kong", Image: "kong", Scope: "dx_demo", Aliases: []string{"kong"},
				Binds: []string{"dx_demo_prefix:/var/run/kong"}, VolumeOptions: map[string]engine.VolumeOptions{"dx_demo_prefix": tt.opts}}
			_, err := e.Create(ctx, spec)
			if tt.wantErr {
				if !errors.Is(err, engine.ErrUnsupported) {
					t.Fatalf("err = %v, want ErrUnsupported", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			d, err := cs.AppsV1().Deployments(nsName("dx_demo")).Get(ctx, workloadName(spec.Name), metav1.GetOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if vols := d.Spec.Template.Spec.Volumes; len(vols) != 1 || !tt.want(vols[0]) {
				t.Errorf("volumes = %+v", vols)
			}
		})
	}
}

func TestEngine_RemoveScope_Volumes_KeptUntilLast(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e, cs := newTest()
	if _, err := e.EnsureScope(ctx, "dx_demo", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Create(ctx, engine.Spec{Name: "dx_demo.db", Image: "postgres", Scope: "dx_demo",
		Aliases: []string{"db"}, Binds: []string{"dx_demo_dbdata:/data"}}); err != nil {
		t.Fatal(err)
	}
	ns := nsName("dx_demo")
	if err := e.RemoveScope(ctx, "dx_demo"); err != nil {
		t.Fatal(err)
	}
	n, err := cs.CoreV1().Namespaces().Get(ctx, ns, metav1.GetOptions{})
	if err != nil || n.Annotations[annRemoved] != "true" {
		t.Fatalf("namespace = %+v, %v", n, err)
	}
	if deps, _ := cs.AppsV1().Deployments(ns).List(ctx, metav1.ListOptions{}); len(deps.Items) != 0 {
		t.Errorf("deployments left: %d", len(deps.Items))
	}
	if svcs, _ := cs.CoreV1().Services(ns).List(ctx, metav1.ListOptions{}); len(svcs.Items) != 0 {
		t.Errorf("services left: %d", len(svcs.Items))
	}

	// Brought up again, the mark goes.
	if _, err := e.EnsureScope(ctx, "dx_demo", nil); err != nil {
		t.Fatal(err)
	}
	n, _ = cs.CoreV1().Namespaces().Get(ctx, ns, metav1.GetOptions{})
	if _, ok := n.Annotations[annRemoved]; ok {
		t.Errorf("mark kept: %v", n.Annotations)
	}

	// Down again, then the last volume removed: the namespace goes.
	if err := e.RemoveScope(ctx, "dx_demo"); err != nil {
		t.Fatal(err)
	}
	if err := e.VolumeRemove(ctx, "dx_demo_dbdata"); err != nil {
		t.Fatal(err)
	}
	if _, err := cs.CoreV1().Namespaces().Get(ctx, ns, metav1.GetOptions{}); err == nil {
		t.Error("namespace kept after its last volume")
	}
}

func TestClaimSize_Cases_Sized(t *testing.T) {
	t.Parallel()
	o, err := volumeOptionsOf(Options{VolumeSize: "10Gi"})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name       string
		size, data int64
		want       string
	}{
		{"nothing known: the default", 0, 0, "10Gi"},
		{"unmeasured copy: the default", 0, -1, "10Gi"},
		{"small copy: the default", 0, 2 << 30, "10Gi"},
		{"big copy: half again, whole GiB", 0, 20 << 30, "30Gi"},
		{"rounded up", 0, 7<<30 + 1, "11Gi"},
		{"named size wins", 3 << 30, 0, "3Gi"},
		{"named size wins over a copy", 50 << 30, 40 << 30, "50Gi"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := o.claimSize(tt.size, tt.data)
			if want := resource.MustParse(tt.want); got.Cmp(want) != 0 {
				t.Errorf("claimSize(%d, %d) = %s, want %s", tt.size, tt.data, got.String(), tt.want)
			}
		})
	}
}

func TestEngine_Create_VolumeRequests_ClaimSized(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e, cs := newTest()
	spec := engine.Spec{Name: "dx_demo.db", Image: "postgres", Scope: "dx_demo",
		Binds:          []string{"dx_demo_dbdata:/data", "dx_demo_cache:/cache"},
		VolumeRequests: map[string]int64{"dx_demo_dbdata": 25 << 30}}
	if _, err := e.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	ns := nsName("dx_demo")
	for vol, want := range map[string]string{"dx_demo_dbdata": "25Gi", "dx_demo_cache": "10Gi"} {
		c, err := cs.CoreV1().PersistentVolumeClaims(ns).Get(ctx, claimName(vol), metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if got := c.Spec.Resources.Requests[corev1.ResourceStorage]; got.Cmp(resource.MustParse(want)) != 0 {
			t.Errorf("%s asks for %s, want %s", vol, got.String(), want)
		}
	}
}

func TestEngine_VolumeImport_DataOverSize_Refused(t *testing.T) {
	t.Parallel()
	e, cs := newTest()
	v := engine.NewVolume{Size: 1 << 30, Data: 2 << 30}
	if _, err := e.VolumeImport(context.Background(), "dx_demo", "dx_demo_db", v, strings.NewReader("")); err == nil {
		t.Fatal("2Gi copied into a 1Gi volume")
	}
	if list, _ := cs.CoreV1().PersistentVolumeClaims("").List(context.Background(), metav1.ListOptions{}); len(list.Items) != 0 {
		t.Errorf("claims made: %d", len(list.Items))
	}
}
