package kube

import (
	"context"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/kubernetes/fake"

	"displacer.sh/displacer/internal/engine"
)

func TestObjName_DisplacerNames_ValidAndDistinct(t *testing.T) {
	t.Parallel()
	names := []string{"dx_1a2b3c4d5e6f.demo_web_db", "dx_1a2b3c4d5e6f.demo_web_DB", "x", strings.Repeat("long_name.", 20)}
	seen := map[string]bool{}
	for _, n := range names {
		for _, got := range []string{nsName(n), workloadName(n)} {
			if errs := validation.IsDNS1123Label(got); len(errs) > 0 {
				t.Errorf("%q -> %q: %v", n, got, errs)
			}
		}
		if seen[workloadName(n)] {
			t.Errorf("%q: name collides", n)
		}
		seen[workloadName(n)] = true
	}
}

func TestLabelValue_Invalid_Hashed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		same bool
	}{
		{"demo", true},
		{"a.b_c-d", true},
		{"dx_x/y", false},
		{strings.Repeat("a", 70), false},
	}
	for _, tt := range tests {
		got := labelValue(tt.in)
		if (got == tt.in) != tt.same || len(validation.IsValidLabelValue(got)) > 0 {
			t.Errorf("labelValue(%q) = %q", tt.in, got)
		}
	}
}

func newTest() (*Engine, *fake.Clientset) {
	cs := fake.NewClientset()
	return newWith(cs, "10.42.0.9"), cs
}

func TestEngine_Lifecycle_DeploymentAndAlias(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e, cs := newTest()
	labels := map[string]string{"io.displacer.project": "demo", "io.displacer.instance": "dx_x/y"}
	if _, err := e.EnsureScope(ctx, "dx_demo", map[string]string{"io.displacer.project": "demo"}); err != nil {
		t.Fatal(err)
	}
	spec := engine.Spec{Name: "dx_demo.api", Image: "nginx", Scope: "dx_demo", Aliases: []string{"api"},
		Ports: []int{80}, Labels: labels, Env: []string{"A=1"}}
	id, err := e.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	w, err := e.Inspect(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if w.Name != "dx_demo.api" || w.Labels["io.displacer.instance"] != "dx_x/y" || w.State != engine.StateCreated {
		t.Errorf("inspect = %+v", w)
	}
	if err := e.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	ns := nsName("dx_demo")
	d, _ := cs.AppsV1().Deployments(ns).Get(ctx, workloadName(id), metav1.GetOptions{})
	if *d.Spec.Replicas != 1 {
		t.Errorf("replicas = %d", *d.Spec.Replicas)
	}
	svc, err := cs.CoreV1().Services(ns).Get(ctx, "api", metav1.GetOptions{})
	if err != nil || svc.Spec.Selector[labelWorkload] != hashOf(id) {
		t.Fatalf("alias = %+v, %v", svc, err)
	}

	// A list by a label value Kubernetes refuses still finds it.
	list, err := e.List(ctx, "io.displacer.instance=dx_x/y")
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %v, %v", list, err)
	}

	if svc.Spec.ClusterIP != corev1.ClusterIPNone {
		t.Errorf("alias not headless: %q", svc.Spec.ClusterIP)
	}

	// Removing it and making a stand-in moves the alias to the stand-in.
	if err := e.Remove(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Inspect(ctx, id); !isNotFound(err) {
		t.Fatalf("after remove: %v", err)
	}
	spec.Name = "dx_demo.api-standin"
	if _, err := e.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	svc, _ = cs.CoreV1().Services(ns).Get(ctx, "api", metav1.GetOptions{})
	if svc.Spec.Selector[labelWorkload] != hashOf(spec.Name) {
		t.Errorf("alias after replace = %+v", svc.Spec)
	}

	scopes, err := e.ListScopes(ctx, "io.displacer.project=demo")
	if err != nil || scopes["dx_demo"]["io.displacer.project"] != "demo" {
		t.Errorf("scopes = %v, %v", scopes, err)
	}
}

func TestEngine_Create_Unsupported_Refused(t *testing.T) {
	t.Parallel()
	e, _ := newTest()
	_, err := e.Create(context.Background(), engine.Spec{Name: "a", Image: "x", Scope: "s", Binds: []string{"/src:/app"}})
	if err == nil {
		t.Error("bind mount accepted")
	}
	_, err = e.Create(context.Background(), engine.Spec{Name: "b", Image: "x", Scope: "s", Aliases: []string{"my_db"}})
	if err == nil {
		t.Error("alias with an underscore accepted")
	}
}

func TestWorkloadOf_PodStates_DockerLike(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	started := metav1.NewTime(now.Add(-time.Hour))
	spec := podSpecOrFatal(t, engine.Spec{Name: "w", Image: "img", Ports: []int{5432},
		Health: &engine.Healthcheck{Test: []string{"CMD-SHELL", "pg_isready"}}})
	o := object{ann: annotate("w", map[string]string{"k": "v"})}
	o.dep = deployment(spec, 1)
	pod := func(cs corev1.ContainerStatus) []corev1.Pod {
		cs.Name = mainContainer
		return []corev1.Pod{{Status: corev1.PodStatus{PodIP: "10.42.0.5", ContainerStatuses: []corev1.ContainerStatus{cs}}}}
	}
	tests := []struct {
		name   string
		pods   []corev1.Pod
		state  engine.State
		health string
		status string
	}{
		{"no pod", nil, engine.StateCreated, "", "Created"},
		{"ready", pod(corev1.ContainerStatus{Ready: true, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{StartedAt: started}}}),
			engine.StateRunning, engine.HealthHealthy, "Up About an hour (healthy)"},
		{"starting", pod(corev1.ContainerStatus{State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{StartedAt: started}}}),
			engine.StateRunning, engine.HealthStarting, "Up About an hour (starting)"},
		{"pulling", pod(corev1.ContainerStatus{State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ContainerCreating"}}}),
			engine.StateCreated, "", "Pending: ContainerCreating "},
		{"pull refused", pod(corev1.ContainerStatus{State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ImagePullBackOff", Message: "401 Unauthorized"}}}),
			engine.StateDead, "", "Can't pull its image: 401 Unauthorized"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := workloadOf(o, tt.pods, now)
			if w.State != tt.state || w.Health != tt.health || w.Status != tt.status {
				t.Errorf("got %s %s %q", w.State, w.Health, w.Status)
			}
			if tt.pods != nil && w.Ports[5432] != "10.42.0.5:5432" {
				t.Errorf("ports = %v", w.Ports)
			}
		})
	}
}

func TestSecurityContext_NamedUser_Refused(t *testing.T) {
	t.Parallel()
	if _, err := securityContext("postgres"); err == nil {
		t.Error("named user accepted")
	}
	sc, err := securityContext("1000:1000")
	if err != nil || *sc.RunAsUser != 1000 || *sc.RunAsGroup != 1000 {
		t.Errorf("1000:1000 = %+v, %v", sc, err)
	}
}

func TestProbe_ComposeTests_Commands(t *testing.T) {
	t.Parallel()
	tests := []struct {
		test []string
		want string
	}{
		{[]string{"CMD", "curl", "-f", "x"}, "curl -f x"},
		{[]string{"CMD-SHELL", "pg_isready -U x"}, "sh -c pg_isready -U x"},
		{[]string{"NONE"}, ""},
	}
	for _, tt := range tests {
		p := probe(&engine.Healthcheck{Test: tt.test})
		got := ""
		if p != nil {
			got = strings.Join(p.Exec.Command, " ")
		}
		if got != tt.want {
			t.Errorf("%v -> %q, want %q", tt.test, got, tt.want)
		}
	}
}

func podSpecOrFatal(t *testing.T, s engine.Spec) corev1.PodSpec {
	t.Helper()
	p, err := podSpec(s)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func deployment(spec corev1.PodSpec, replicas int32) *appsv1.Deployment {
	d := &appsv1.Deployment{}
	d.Spec.Replicas = &replicas
	d.Spec.Template.Spec = spec
	return d
}

func TestParseUsage_ProcAndCgroup_Counters(t *testing.T) {
	t.Parallel()
	out := `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo:  900      9    0    0    0     0          0         0      900       9    0    0    0     0       0          0
  eth0: 1500     12    0    0    0     0          0         0     2500      20    0    0    0     0       0          0
==cpu
usage_usec 2000
user_usec 1500
==mem
10000
==stat
anon 5000
inactive_file 4000
==cpus
4
`
	u := parseUsage(out, time.Time{})
	if u.RxB != 0 || u.TxB != 2500 || u.CPU != 2_000_000 || u.Mem != 6000 || u.Online != 4 {
		t.Errorf("usage = %+v", u)
	}
}
