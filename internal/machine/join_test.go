package machine

import (
	"context"
	"encoding/json"
	"maps"
	"net"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"displacer.sh/displacer/internal/control"
	"displacer.sh/displacer/internal/control/controltest"
	"displacer.sh/displacer/internal/controlstore"
	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// controlNode is a control plane serving f's team on a mesh node.
type controlNode struct {
	srv  *control.Server
	id   *tunnel.Identity
	addr string
}

// newControlNode starts a control plane with f's control key, serving its
// RPCs on a loopback mesh node until the test ends.
func newControlNode(t *testing.T, f *team) *controlNode {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	store, err := controlstore.Open(ctx, filepath.Join(t.TempDir(), "control.db"))
	if err != nil {
		t.Fatal(err)
	}
	var ms *mesh.Mesh
	srv, err := control.New(ctx, control.Options{Store: store, Key: f.ctl, Name: "control", Log: discard, Extensions: []control.Extension{controltest.NewEnroll().Extension},
		Push: func(ctx context.Context, fp, method string, params any) error {
			p, err := ms.PeerByFingerprint(fp)
			if err != nil {
				return err
			}
			return p.Call(ctx, method, params, nil)
		}})
	if err != nil {
		t.Fatal(err)
	}
	id := mustIdentity(t)
	ms = mesh.New(ctx, mesh.Config{Name: "control", Identity: id, Role: mesh.RoleControl, RPCs: srv.RPCs(), Log: discard})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = ms.Listen(ctx, ln); close(done) }()
	t.Cleanup(func() { cancel(); ms.Close(); <-done; srv.Close(); _ = store.Close() })
	return &controlNode{srv: srv, id: id, addr: ln.Addr().String()}
}

// owner is a control client acting as the owner's device, in process.
func (c *controlNode) owner(f *team) control.Client {
	return control.Client{C: c.srv.Local(f.ownerDev.tls.Fingerprint, "olive")}
}

// appendAll appends f's records the control plane doesn't have yet.
func (c *controlNode) appendAll(t *testing.T, f *team, from int) {
	t.Helper()
	for _, r := range f.recs[from:] {
		if _, err := c.owner(f).Append(t.Context(), r); err != nil {
			t.Fatalf("append %s: %v", r.Kind, err)
		}
	}
}

// TestJoin_ThroughControlPlane_JoinsAndFollows enrolls through a control
// plane. The machine asks with a one-time code, and the admin sees the
// request, compares the words and approves it with a signed machine.add.
// The machine takes the log. From then on records the control plane takes
// are pushed to it, and it fetches the envelopes sealed to it when they're
// needed.
func TestJoin_ThroughControlPlane_JoinsAndFollows(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	f := newTeam(t)
	cn := newControlNode(t, f)
	cn.appendAll(t, f, 0)
	inv, err := cn.owner(f).Invite(ctx, wire.CtlInviteParams{Team: f.id, Kind: wire.CtlKindMachine, Name: "devbox"})
	if err != nil {
		t.Fatal(err)
	}

	s := newServer(t, "devbox", "", nil)
	info := ControlInfo{Name: "control", Fingerprint: cn.id.Fingerprint, Addr: cn.addr}
	s.mesh.AddLink(mesh.LinkSpec{Name: "control", Kind: mesh.KindControl, Fingerprint: cn.id.Fingerprint,
		Addrs: []string{cn.addr}, Dial: true})
	ctl := func(ctx context.Context) (control.Caller, error) { return s.mesh.Session(ctx, "control") }
	c, err := ctl(ctx)
	if err != nil {
		t.Fatal(err)
	}
	joined := make(chan error, 1)
	var shown []string
	go func() {
		joined <- s.m.Join(ctx, c, JoinOptions{Team: f.id, Code: inv.Code, Control: info, Poll: 20 * time.Millisecond,
			Words: func(w []string) { shown = w }})
	}()

	var req wire.CtlEnrollment
	waitFor(t, "the request", func() bool {
		ps, err := cn.owner(f).Pending(ctx, f.id)
		if err != nil || len(ps) != 1 {
			return false
		}
		req = ps[0]
		return true
	})
	if !slices.Equal(req.Words, s.m.Words()) || req.TLS != s.id.Fingerprint || req.Name != "devbox" {
		t.Fatalf("request: %+v", req)
	}
	r := f.sign(f.admin, trust.KindMachineAdd, trust.MachineAddBody{Name: req.Name, Key: req.Key, TLS: req.TLS, Tags: []string{"env:dev"}})
	if err := cn.owner(f).Approve(ctx, req.ID, r); err != nil {
		t.Fatal(err)
	}
	if err := f.st.Apply(r); err != nil {
		t.Fatal(err)
	}
	f.recs = append(f.recs, r)
	if err := <-joined; err != nil {
		t.Fatalf("join: %v", err)
	}
	if s.m.Team() != f.id || !slices.Equal(shown, s.m.Words()) {
		t.Fatalf("after joining: team %q, words %v", s.m.Team(), shown)
	}
	if got, ok := s.m.Control(); !ok || got != info {
		t.Errorf("control %+v, %v", got, ok)
	}

	runCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { s.m.Run(runCtx, &effects{}, ctl); close(done) }()
	defer func() { stop(); <-done }()
	n := len(f.recs)
	values := map[string]string{"TOKEN": "t-1"}
	e, _ := f.sealEnv("dev", 1, values, s.m.Key(), f.admin.Public())
	cn.appendAll(t, f, n)
	waitFor(t, "the pushed env.set", func() bool { h, _ := s.m.Log().Head(); return h == uint64(len(f.recs)) })

	b, _ := json.Marshal(e)
	if err := cn.owner(f).EnvPut(ctx, wire.CtlEnvPutParams{Team: f.id, Env: "dev", Version: 1, Envelope: b}); err != nil {
		t.Fatal(err)
	}
	got, err := s.m.Secrets(ctx, f.member[:12], "dev")
	if err != nil || !maps.Equal(got, values) {
		t.Fatalf("secrets from the control plane: %v", err)
	}
}
