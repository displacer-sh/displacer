package controller

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"displacer.sh/displacer/internal/wire"
)

// startNode runs services the way a node does, without containers: a
// service is ready once the services it needs have started, and one that
// crashes fails its wait. It logs "run X" and "ready X" in the order they
// happen.
type startNode struct {
	Node
	ver   *NodeVersion        // its build; nil is this build
	needs map[string][]string // a service is ready once these have started
	crash map[string]bool     // exits instead of turning ready
	sick  map[string]bool     // still unhealthy when the wait runs out

	mu      sync.Mutex
	started map[string]bool
	log     []string
	ran     []wire.ServiceSpec
	waits   int
}

func (n *startNode) Name() string { return "laptop" }

func (n *startNode) Version(context.Context) (NodeVersion, error) {
	if n.ver == nil {
		return NodeVersion{Version: wire.This()}, nil
	}
	return *n.ver, nil
}

func (n *startNode) RunService(ctx context.Context, s wire.ServiceSpec) error {
	n.mu.Lock()
	n.started[s.Service] = true
	n.log = append(n.log, "run "+s.Service)
	n.ran = append(n.ran, s)
	n.mu.Unlock()
	if s.NoWait {
		return nil
	}
	return n.wait(ctx, s.Service)
}

func (n *startNode) WaitService(ctx context.Context, r wire.Ref) error {
	n.mu.Lock()
	n.waits++
	n.mu.Unlock()
	return n.wait(ctx, r.Service)
}

func (n *startNode) wait(ctx context.Context, svc string) error {
	for {
		if n.crash[svc] {
			return fmt.Errorf("dx_demo_%s exited", svc)
		}
		if n.sick[svc] { // in words, as from another node
			return fmt.Errorf("dx_demo_%s is unhealthy after 3m0s", svc)
		}
		n.mu.Lock()
		ready := !slices.ContainsFunc(n.needs[svc], func(d string) bool { return !n.started[d] })
		if ready {
			n.log = append(n.log, "ready "+svc)
		}
		n.mu.Unlock()
		if ready {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("dx_demo_%s not ready: %w", svc, ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}
}

func (n *startNode) Status(context.Context, string) ([]wire.ContainerState, error) { return nil, nil }
func (n *startNode) RemoveProxy(context.Context, wire.Ref) error                   { return nil }

// oneNode is a world of one node, this machine.
type oneNode struct{ n Node }

func (o oneNode) Local() Node                          { return o.n }
func (o oneNode) Get(string) Node                      { return o.n }
func (o oneNode) Ensure(context.Context, string) error { return nil }
func (o oneNode) Info(name string) NodeStatus          { return NodeStatus{Name: name, Connected: true} }
func (o oneNode) Known(name string) bool               { return name == o.n.Name() }

func TestStartReals_DependsOn_StartsTogetherWaitingOnlyWhereAsked(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		services  []string
		dependsOn map[string][]string // service -> its depends_on
		healthy   map[string][]string // service -> those with service_healthy
		jobFor    map[string][]string // job -> who waits for it to finish
		needs     map[string][]string
		crash     []string
		sick      []string
		notUp     bool // a move's or a sync's reconcile, not up's
		ver       *NodeVersion
		before    [][2]string // each pair: the first is logged before the second
		notLogged []string
		wantErr   string
		wantWaits int // -1: any, as a failure stops the others when it stops them
	}{
		{
			name:     "no depends_on, a's healthcheck needs b: both come up",
			services: []string{"a", "b"},
			needs:    map[string][]string{"a": {"b"}},
			before:   [][2]string{{"run b", "ready a"}},
			// Starting a alone and waiting for it would time out.
			wantWaits: 2,
		},
		{
			name:      "service_healthy: api starts once db is ready",
			services:  []string{"api", "db"},
			dependsOn: map[string][]string{"api": {"db"}},
			healthy:   map[string][]string{"api": {"db"}},
			before:    [][2]string{{"ready db", "run api"}},
			wantWaits: 2,
		},
		{
			name:      "service_started: api starts before db is ready",
			services:  []string{"api", "db"},
			dependsOn: map[string][]string{"api": {"db"}},
			needs:     map[string][]string{"db": {"api"}},
			before:    [][2]string{{"run db", "run api"}, {"run api", "ready db"}},
			wantWaits: 2,
		},
		{
			name:      "service_completed_successfully: api starts once the job has finished",
			services:  []string{"api", "migrate"},
			dependsOn: map[string][]string{"api": {"migrate"}},
			jobFor:    map[string][]string{"migrate": {"api"}},
			before:    [][2]string{{"ready migrate", "run api"}},
			wantWaits: 2,
		},
		{
			name:      "a service that crashes fails up",
			services:  []string{"api", "db"},
			crash:     []string{"api"},
			wantErr:   "api: dx_demo_api exited",
			wantWaits: -1,
		},
		{
			name:      "a dependency that crashes: its dependent never starts",
			services:  []string{"api", "db"},
			dependsOn: map[string][]string{"api": {"db"}},
			healthy:   map[string][]string{"api": {"db"}},
			crash:     []string{"db"},
			notLogged: []string{"run api"},
			wantErr:   "db: dx_demo_db exited",
			wantWaits: 1,
		},
		{
			name:      "unhealthy, nothing needs it healthy: left running, up goes on",
			services:  []string{"es", "kibana"},
			dependsOn: map[string][]string{"kibana": {"es"}},
			sick:      []string{"es"},
			before:    [][2]string{{"run es", "run kibana"}},
			wantWaits: 2,
		},
		{
			name:      "unhealthy, a service_healthy dependent: up fails before it starts",
			services:  []string{"api", "db"},
			dependsOn: map[string][]string{"api": {"db"}},
			healthy:   map[string][]string{"api": {"db"}},
			sick:      []string{"db"},
			notLogged: []string{"run api"},
			wantErr:   "db: dx_demo_db is unhealthy",
			wantWaits: 1,
		},
		{
			name:      "unhealthy outside up, as in a move: it fails, to go back",
			services:  []string{"es"},
			sick:      []string{"es"},
			notUp:     true,
			wantErr:   "es: dx_demo_es is unhealthy",
			wantWaits: 1,
		},
		{
			name:      "a node without waitService waits in RunService, still together",
			services:  []string{"a", "b"},
			needs:     map[string][]string{"a": {"b"}},
			ver:       olderBuild(wire.FeatWaitService),
			before:    [][2]string{{"run b", "ready a"}},
			wantWaits: 0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := testProject(tt.services...)
			p.Dir = t.TempDir()
			for svc, deps := range tt.dependsOn {
				p.Services[svc].DependsOn = deps
			}
			for svc, deps := range tt.healthy {
				p.Services[svc].Healthy = deps
			}
			for job, waiters := range tt.jobFor {
				p.Services[job].JobFor = waiters
			}
			n := &startNode{ver: tt.ver, needs: tt.needs, started: map[string]bool{}, crash: map[string]bool{}, sick: map[string]bool{}}
			for _, s := range tt.crash {
				n.crash[s] = true
			}
			for _, s := range tt.sick {
				n.sick[s] = true
			}
			c := New(Deps{Project: p, Nodes: oneNode{n}})
			c.atUp = !tt.notUp
			for _, s := range tt.services {
				c.placement[s] = "laptop"
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			err := c.startReals(ctx, c.plan())

			if tt.wantErr == "" && err != nil {
				t.Fatalf("startReals: %v (log %q)", err, n.log)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("startReals = %v, want %q", err, tt.wantErr)
			}
			n.mu.Lock()
			defer n.mu.Unlock()
			for _, b := range tt.before {
				i, j := slices.Index(n.log, b[0]), slices.Index(n.log, b[1])
				if i < 0 || j < 0 || i > j {
					t.Errorf("log %q: want %q before %q", n.log, b[0], b[1])
				}
			}
			for _, e := range tt.notLogged {
				if slices.Contains(n.log, e) {
					t.Errorf("log %q has %q", n.log, e)
				}
			}
			if tt.wantWaits >= 0 && n.waits != tt.wantWaits {
				t.Errorf("waits = %d, want %d", n.waits, tt.wantWaits)
			}
			for _, s := range n.ran {
				if s.NoWait != (tt.ver == nil) {
					t.Errorf("%s ran with NoWait %v on build %v", s.Service, s.NoWait, tt.ver)
				}
			}
		})
	}
}
