package device

import (
	"context"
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
)

// controlNode is a standalone control plane listening on loopback.
func controlNode(t *testing.T) ControlRef {
	t.Helper()
	ctx := t.Context()
	store, err := controlstore.Open(ctx, filepath.Join(t.TempDir(), "control.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	key, err := trust.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	id := identity(t)
	var m *mesh.Mesh
	srv, err := control.New(ctx, control.Options{Store: store, Key: key, Name: "control", Log: quiet, Extensions: []control.Extension{controltest.NewEnroll().Extension},
		Push: func(ctx context.Context, fp, method string, params any) error {
			p, err := m.PeerByFingerprint(fp)
			if err != nil {
				return err
			}
			return p.Call(ctx, method, params, nil)
		}})
	if err != nil {
		t.Fatal(err)
	}
	m = mesh.New(ctx, mesh.Config{Name: "control", Identity: id, Role: mesh.RoleControl, RPCs: srv.RPCs(), Log: quiet})
	t.Cleanup(func() { m.Close(); srv.Close() })
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = m.Listen(ctx, ln) }()
	return ControlRef{Name: "control", Addr: ln.Addr().String(), Fingerprint: id.Fingerprint}
}

// meshDevice is a device whose daemon mesh reaches control planes as the
// daemon's does.
func meshDevice(t *testing.T, name string) *Device {
	t.Helper()
	d, _ := meshDeviceAt(t, name, t.TempDir(), identity(t), nil)
	return d
}

// meshDeviceAt opens the device in dir with identity id and its mesh;
// pushes to machines go to p. The returned func closes both.
func meshDeviceAt(t *testing.T, name, dir string, id *tunnel.Identity, p *pushes) (*Device, func()) {
	t.Helper()
	var m *mesh.Mesh
	remote := func(ctx context.Context, c ControlRef) (control.Caller, error) {
		m.AddLink(mesh.LinkSpec{Name: c.Name, Kind: ControlKind, Fingerprint: c.Fingerprint, Addrs: []string{c.Addr}, Dial: true})
		return m.Session(ctx, c.Name)
	}
	o := Options{Name: name, Remote: remote}
	if p != nil {
		o.Push = p.push
	}
	d := openDevice(t, dir, id, o)
	m = mesh.New(t.Context(), mesh.Config{Name: name, Identity: id, Role: mesh.RoleLaptop, Log: quiet, RPCs: d.RPCs()})
	t.Cleanup(m.Close)
	return d, func() { d.Close(); m.Close() }
}

func TestStartJoin_AdminApproves_JoinsTeam(t *testing.T) {
	t.Parallel()
	ref := controlNode(t)
	admin := meshDevice(t, "olive-mbp")
	if err := admin.Create(t.Context(), CreateOptions{Name: "Acme", Identity: "olive@acme.dev", Control: &ref}); err != nil {
		t.Fatal(err)
	}
	inv, err := admin.Invite(t.Context(), "Mel@acme.dev", "Mel", "")
	if err != nil {
		t.Fatal(err)
	}
	if inv.Person.Role != trust.RoleMember || inv.Person.Identity != "mel@acme.dev" {
		t.Errorf("invited %+v", inv.Person)
	}

	mel := meshDevice(t, "mel-mbp")
	req, err := mel.StartJoin(t.Context(), inv.Code, ref)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := mel.Joining(); !ok || got != ref {
		t.Errorf("Joining() = %+v, %v while waiting; want %+v", got, ok, ref)
	}
	pending, err := admin.Pending(t.Context())
	if err != nil || len(pending) != 1 || !slices.Equal(pending[0].Words, req.Words) {
		t.Fatalf("pending %+v, %v; want words %v", pending, err, req.Words)
	}
	if _, err := admin.Approve(t.Context(), pending[0].ID, nil); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	tf, err := mel.WaitJoin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := mel.Joining(); ok {
		t.Error("Joining() still set after the join finished")
	}
	if tf.Person != inv.Person.ID || tf.Control.Embedded {
		t.Errorf("joined as %+v", tf)
	}
	if _, err := mel.RenewCert(t.Context()); err != nil {
		t.Errorf("member's certificate: %v", err)
	}
	if err := mel.SetPolicy(t.Context(), "grants: []\n"); err == nil {
		t.Error("a member changed the policy")
	}
	if _, err := mel.StartJoin(t.Context(), inv.Code, ref); err == nil {
		t.Error("joined a second team")
	}
}

func TestSplitCode_Shapes_SplitOrRefused(t *testing.T) {
	t.Parallel()
	team, err := trust.NewID()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, code, team, oneTime string
		wantErr                   bool
	}{
		{name: "colon", code: team + ":abc", team: team, oneTime: "abc"},
		{name: "dot", code: team + ".abc", team: team, oneTime: "abc"},
		{name: "spaces trimmed", code: "  " + team + ":abc\n", team: team, oneTime: "abc"},
		{name: "no separator", code: "nodot", wantErr: true},
		{name: "bad team", code: "short:abc", wantErr: true},
		{name: "no code", code: team + ":", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			gotTeam, gotCode, err := SplitCode(tt.code)
			if (err != nil) != tt.wantErr {
				t.Fatalf("SplitCode(%q) err = %v", tt.code, err)
			}
			if gotTeam != tt.team || gotCode != tt.oneTime {
				t.Errorf("SplitCode(%q) = %q, %q; want %q, %q", tt.code, gotTeam, gotCode, tt.team, tt.oneTime)
			}
		})
	}
}

func TestStartJoin_BadCode_Refused(t *testing.T) {
	t.Parallel()
	ref := controlNode(t)
	d := meshDevice(t, "mel-mbp")
	team, _ := trust.NewID()
	for _, code := range []string{"nodot", "short.x", team + ".wrong"} {
		if _, err := d.StartJoin(t.Context(), code, ref); err == nil {
			t.Errorf("code %q taken", code)
		}
	}
}
