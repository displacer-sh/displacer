package compose

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestLoad_Replicas_CountAndHostPorts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, svc string
		replicas  int
		published []PortMapping
	}{
		{"none", "{image: x, ports: ['8080:80']}", 1, []PortMapping{{Host: 8080, Container: 80}}},
		{"deploy.replicas", "{image: x, deploy: {replicas: 3}}", 3, nil},
		{"scale", "{image: x, scale: 2}", 2, nil},
		{"one fixed port, balanced", "{image: x, deploy: {replicas: 3}, ports: ['8080:80']}", 3, []PortMapping{{Host: 8080, Container: 80}}},
		{"a range, a port each", "{image: x, deploy: {replicas: 3}, ports: ['127.0.0.1:8080-8082:80']}", 3, []PortMapping{
			{HostIP: "127.0.0.1", Host: 8080, Container: 80, Replica: 1},
			{HostIP: "127.0.0.1", Host: 8081, Container: 80, Replica: 2},
			{HostIP: "127.0.0.1", Host: 8082, Container: 80, Replica: 3},
		}},
		{"a range longer than the replicas", "{image: x, deploy: {replicas: 2}, ports: ['9000-9009:80']}", 2, []PortMapping{
			{Host: 9000, Container: 80, Replica: 1}, {Host: 9001, Container: 80, Replica: 2},
		}},
		{"a range shorter than the replicas", "{image: x, deploy: {replicas: 3}, ports: ['9000-9001:80']}", 3, []PortMapping{
			{Host: 9000, Container: 80, Replica: 1}, {Host: 9001, Container: 80, Replica: 2},
		}},
		{"a range with one replica takes its first port", "{image: x, ports: ['9000-9002:80']}", 1, []PortMapping{{Host: 9000, Container: 80}}},
		{"zero replicas run one", "{image: x, deploy: {replicas: 0}}", 1, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := load(t, "services:\n  a: "+tc.svc+"\n").Services["a"]
			if s.Replicas != tc.replicas || !reflect.DeepEqual(s.Published, tc.published) {
				t.Errorf("replicas %d, published %+v; want %d, %+v", s.Replicas, s.Published, tc.replicas, tc.published)
			}
		})
	}
}

func TestLoad_ReplicasOfAFollower_RunsOneWithAWarning(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, yml, svc, why string }{
		{"job", "services:\n  init: {image: x, deploy: {replicas: 2}}\n  app: {image: y, depends_on: {init: {condition: service_completed_successfully}}}\n", "init", "one-shot job"},
		{"network sharer", "services:\n  side: {image: x, scale: 3, network_mode: 'service:app'}\n  app: {image: y}\n", "side", "shares app's network"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := load(t, tc.yml)
			s := p.Services[tc.svc]
			if s.Replicas != 1 || slices.ContainsFunc(s.Published, func(pm PortMapping) bool { return pm.Replica != 0 }) || len(s.Published) > 1 {
				t.Errorf("replicas %d, published %+v; want one, and one unassigned port at most", s.Replicas, s.Published)
			}
			if w := strings.Join(p.Warnings(), "\n"); !strings.Contains(w, "deploy.replicas") || !strings.Contains(w, tc.why) {
				t.Errorf("warnings = %q, want one about replicas saying %q", w, tc.why)
			}
		})
	}
}

func TestService_ReplicaAliases_ComposeContainerNames(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		replicas int
		want     []string
	}{
		{0, nil},
		{1, nil},
		{3, []string{"windmill-windmill_worker-1", "windmill-windmill_worker-2", "windmill-windmill_worker-3"}},
	} {
		s := &Service{Name: "windmill_worker", Replicas: tc.replicas}
		if got := s.ReplicaAliases("windmill"); !slices.Equal(got, tc.want) {
			t.Errorf("%d replicas: %q, want %q", tc.replicas, got, tc.want)
		}
	}
}
