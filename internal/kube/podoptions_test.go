package kube

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"displacer.sh/displacer/internal/engine"
)

func TestPodSpec_Options_Applied(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		o     engine.Options
		check func(corev1.PodSpec) bool
	}{
		{"working_dir, tty", engine.Options{WorkingDir: "/src", Tty: true, StdinOpen: true}, func(p corev1.PodSpec) bool {
			c := p.Containers[0]
			return c.WorkingDir == "/src" && c.TTY && c.Stdin
		}},
		{"caps, privileged, read_only", engine.Options{CapAdd: []string{"CAP_NET_ADMIN"}, CapDrop: []string{"all"}, Privileged: true, ReadOnly: true}, func(p corev1.PodSpec) bool {
			sc := p.Containers[0].SecurityContext
			return reflect.DeepEqual(sc.Capabilities.Add, []corev1.Capability{"NET_ADMIN"}) && reflect.DeepEqual(sc.Capabilities.Drop, []corev1.Capability{"ALL"}) &&
				*sc.Privileged && *sc.ReadOnlyRootFilesystem
		}},
		{"stop_grace_period", engine.Options{StopGracePeriod: 45 * time.Second}, func(p corev1.PodSpec) bool { return *p.TerminationGracePeriodSeconds == 45 }},
		{"sysctls", engine.Options{Sysctls: map[string]string{"net.core.somaxconn": "1024", "kernel.shm_rmid_forced": "1"}}, func(p corev1.PodSpec) bool {
			s := p.SecurityContext.Sysctls
			return len(s) == 2 && s[0].Name == "kernel.shm_rmid_forced"
		}},
		{"hostname", engine.Options{Hostname: "box"}, func(p corev1.PodSpec) bool { return p.Hostname == "box" }},
		{"extra_hosts", engine.Options{ExtraHosts: []string{"a:10.0.0.1", "b:10.0.0.1", "c:10.0.0.2"}}, func(p corev1.PodSpec) bool {
			return reflect.DeepEqual(p.HostAliases, []corev1.HostAlias{{IP: "10.0.0.1", Hostnames: []string{"a", "b"}}, {IP: "10.0.0.2", Hostnames: []string{"c"}}})
		}},
		{"tmpfs and shm", engine.Options{Tmpfs: []string{"/run", "/tmp:size=64m,mode=1777"}, ShmSize: 1 << 28}, func(p corev1.PodSpec) bool {
			m := p.Containers[0].VolumeMounts
			return len(p.Volumes) == 3 && len(m) == 3 && m[1].MountPath == "/tmp" && m[2].MountPath == "/dev/shm" &&
				p.Volumes[1].EmptyDir.SizeLimit.Value() == 64<<20 && p.Volumes[2].EmptyDir.Medium == corev1.StorageMediumMemory
		}},
		{"platform", engine.Options{Platform: "linux/arm64"}, func(p corev1.PodSpec) bool {
			return p.NodeSelector[corev1.LabelOSStable] == "linux" && p.NodeSelector[corev1.LabelArchStable] == "arm64"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := podSpecOrFatal(t, engine.Spec{Name: "a", Image: "x", Options: tc.o})
			if !tc.check(p) {
				t.Errorf("pod = %+v", p)
			}
		})
	}
}

func TestPodSpec_NoEquivalent_Refused(t *testing.T) {
	t.Parallel()
	yes := true
	for _, tc := range []struct {
		name string
		o    engine.Options
		want string
	}{
		{"devices", engine.Options{Devices: []string{"/dev/fuse"}}, "devices"},
		{"ulimits and init", engine.Options{Ulimits: []string{"nofile=1"}, Init: &yes}, "ulimits, init"},
		{"stop_signal", engine.Options{StopSignal: "SIGINT"}, "stop_signal"},
		{"security_opt", engine.Options{SecurityOpt: []string{"seccomp=unconfined"}}, "security_opt"},
		{"pull never", engine.Options{PullPolicy: "never"}, "pull_policy never"},
		{"bad hostname", engine.Options{Hostname: "Box_1"}, "hostname"},
		{"another's network", engine.Options{}, "network_mode: service:X"},
		{"host network", engine.Options{}, "network_mode host"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := engine.Spec{Name: "a", Image: "x", Options: tc.o}
			if tc.name == "another's network" {
				s.NetworkOf = "dx_demo_box_server"
			}
			if tc.name == "host network" {
				s.NetworkMode = engine.NetworkHost
			}
			_, err := podSpec(s)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want one naming %q", err, tc.want)
			}
		})
	}
}

func TestCaps_Unsupported_ListsWhatPodsRefuse(t *testing.T) {
	t.Parallel()
	e, _ := newTest()
	if got := e.Caps().Unsupported; !slices.Equal(got, unsupported) {
		t.Errorf("Unsupported = %v, want %v", got, unsupported)
	}
}

func TestEngine_Create_TmpfsKeptBesideVolumes(t *testing.T) {
	t.Parallel()
	e, cs := newTest()
	ctx := context.Background()
	if _, err := e.Create(ctx, engine.Spec{Name: "a", Image: "x", Scope: "s", Binds: []string{"data:/data"},
		Options: engine.Options{Tmpfs: []string{"/run"}}}); err != nil {
		t.Fatal(err)
	}
	d, err := cs.AppsV1().Deployments(nsName("s")).Get(ctx, workloadName("a"), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, m := range d.Spec.Template.Spec.Containers[0].VolumeMounts {
		paths = append(paths, m.MountPath)
	}
	if !slices.Equal(paths, []string{"/run", "/data"}) {
		t.Errorf("mounts = %v, want /run and /data", paths)
	}
}
