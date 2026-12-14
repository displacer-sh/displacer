package node

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"displacer.sh/displacer/internal/policy"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// asker is an Authorize that records what it is asked and refuses what
// refuse picks.
type asker struct {
	mu     sync.Mutex
	ops    []Op
	refuse func(Op) bool
}

var errPolicy = errors.New("not in this team's policy")

func (a *asker) authorize(_ context.Context, _ *tunnel.Peer, op Op) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ops = append(a.ops, op)
	if a.refuse == nil || a.refuse(op) {
		return errPolicy
	}
	return nil
}

func (a *asker) take() []Op {
	a.mu.Lock()
	defer a.mu.Unlock()
	ops := a.ops
	a.ops = nil
	return ops
}

func TestHandler_PersonOps_AskedForTheirCapabilityAndRefused(t *testing.T) {
	f, d := newFakeDocker(t)
	a := &asker{}
	r := New(d, "box", nil, Options{Owned: true, ReadyTimeout: 5 * time.Second,
		OwnerOf: func(*tunnel.Peer) string { return alice }, Authorize: a.authorize})
	api := r.containerName(alice+".demo", "api", "service")
	l := r.labels(alice+".demo", "api", "service")
	l[LabelEnv] = "staging"
	f.add(api, l, true)
	dev, fp := link(t, r)
	ctx := context.Background()
	tests := []struct {
		name, method string
		params       any
		want         Op
	}{
		{"run", wire.MRunService, wire.ServiceSpec{Project: "demo", Service: "api", Image: "x", Environment: "dev"},
			Op{Capability: policy.Run, Service: "api", Env: "dev"}},
		{"logs", wire.MLogs, wire.Ref{Project: "demo", Service: "api"}, Op{Capability: policy.Logs, Service: "api", Env: "staging"}},
		{"exec", wire.MExec, wire.ExecParams{Project: "demo", Service: "api", Cmd: []string{"sh"}},
			Op{Capability: policy.Exec, Service: "api", Env: "staging"}},
		{"remove", wire.MRemoveService, wire.Ref{Project: "demo", Service: "api"}, Op{Capability: policy.Run, Service: "api", Env: "staging"}},
		{"proxy", wire.MRunProxy, wire.ProxySpec{Project: "demo", Service: "web", Ports: []int{80}, Target: "pg"},
			Op{Capability: policy.Run, Service: "web"}},
		{"teardown", wire.MTeardown, wire.Ref{Project: "demo"}, Op{Capability: policy.Run}},
		{"volume send", wire.MVolumeSend, wire.VolumeTransfer{Project: "demo", Volume: "dx_demo_data", Peer: "pg"}, Op{Capability: policy.Run}},
		{"shared server", wire.MUseShared, wire.SharedParams{Spec: wire.ServiceSpec{Project: "demo", Service: "db"}},
			Op{Capability: policy.Run, Service: "db"}},
		{"team base", wire.MTeamBase, wire.TeamBaseParams{Project: "demo"}, Op{Capability: policy.Run}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := dev.Call(ctx, tt.method, tt.params, nil)
			if err == nil || err.Error() != errPolicy.Error() {
				t.Fatalf("err = %v, want the refusal", err)
			}
			want := tt.want
			want.Owner, want.Device, want.Action, want.Project = alice, fp, tt.method, "demo"
			if got := a.take(); len(got) != 1 || got[0] != want {
				t.Fatalf("asked %+v, want %+v", got, want)
			}
		})
	}
	if _, err := dev.Dial(ctx, "", "demo", "api", 80); err == nil || err.Error() != errPolicy.Error() {
		t.Errorf("dial: %v", err)
	}
	if err := dev.Build(ctx, wire.BuildParams{Tag: "demo-api:dev"}, strings.NewReader("")); err == nil || err.Error() != errPolicy.Error() {
		t.Errorf("build: %v", err)
	}
	got := a.take()
	if len(got) != 2 || got[0].Capability != policy.Ports || got[0].Env != "staging" || got[1].Capability != policy.Run || got[1].Action != wire.OpBuild {
		t.Errorf("dial and build asked %+v", got)
	}
	if len(f.created) != 0 || len(f.ran) != 0 || f.containers[api] == nil {
		t.Errorf("a refused op ran: created %v, exec %v", f.created, f.ran)
	}
	var st []wire.ContainerState
	if err := dev.Call(ctx, wire.MStatus, wire.Ref{Project: "demo"}, &st); err != nil || len(st) != 1 {
		t.Errorf("status: %v, %v", st, err)
	}
	if got := a.take(); len(got) != 0 {
		t.Errorf("status asked %+v", got)
	}
}

func TestHandler_StreamFromMachine_NotAsked(t *testing.T) {
	f, d := newFakeDocker(t)
	a := &asker{}
	r := New(d, "box", nil, Options{Owned: true, OwnerOf: func(*tunnel.Peer) string { return "" }, Authorize: a.authorize})
	name := r.containerName("demo", "api", "service")
	f.add(name, r.labels("demo", "api", "service"), true)
	dev, _ := link(t, r)
	if err := dev.Call(context.Background(), wire.MRemoveService, wire.Ref{Project: "demo", Service: "api"}, nil); err != nil {
		t.Fatal(err)
	}
	if got := a.take(); len(got) != 0 || f.containers[name] != nil {
		t.Errorf("asked %+v; container left: %v", got, f.containers[name] != nil)
	}
}

func TestHandler_OwnerOf_NamesWhoseProjectsTheyAre(t *testing.T) {
	tests := []struct {
		name    string
		ownerOf func(*tunnel.Peer) string
		want    func(fp string) string
	}{
		{"nil: the certificate's", nil, tunnel.OwnerID},
		{"a person's", func(*tunnel.Peer) string { return alice }, func(string) string { return alice }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, d := newFakeDocker(t)
			r := New(d, "box", nil, Options{Owned: true, ReadyTimeout: 5 * time.Second, OwnerOf: tt.ownerOf})
			dev, fp := link(t, r)
			if err := dev.Call(context.Background(), wire.MRunService, wire.ServiceSpec{Project: "demo", Service: "api", Image: "x"}, nil); err != nil {
				t.Fatal(err)
			}
			o := tt.want(fp)
			if len(f.created) != 1 || f.created[0].Name != "dx_"+o+".demo_box_api" || f.created[0].Labels[LabelOwner] != o {
				t.Fatalf("created %+v, want %s's", f.created, o)
			}
			r.streams.cut(func(s *sessionStreams) bool { return s.owner == o })
			select {
			case <-dev.Done():
			case <-time.After(5 * time.Second):
				t.Error("the owner's session wasn't known by their owner ID")
			}
		})
	}
}

func TestUseShared_TeamsServerNotRunning_AsksDeploy(t *testing.T) {
	r, f, _ := purgeFixture(t)
	delete(f.containers, r.sharedContainer(teamKey()))
	a := &asker{refuse: func(op Op) bool { return op.Capability == policy.Deploy }}
	r.opts.Authorize = a.authorize
	ctx := withCaller(context.Background(), caller{peer: &tunnel.Peer{Fingerprint: "f00d"}, owner: alice})
	_, err := r.UseShared(ctx, alice, wire.SharedParams{Spec: wire.ServiceSpec{Project: "demo", Service: "db", Image: "postgres:18", Pull: true}, Engine: "postgres"})
	want := Op{Owner: alice, Device: "f00d", Capability: policy.Deploy, Action: wire.MUseShared, Project: "demo", Service: "db"}
	if got := a.take(); !errors.Is(err, errPolicy) || len(got) != 1 || got[0] != want {
		t.Errorf("err %v, asked %+v", err, got)
	}
	if len(f.created) != 0 {
		t.Errorf("started %+v", f.created)
	}
}
