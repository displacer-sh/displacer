package control

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"testing"
	"time"

	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// TestServer_OverMesh_CallsAndPushes runs the control plane as a mesh
// node. A member's device, a mesh node with a link to it, is enrolled
// with its real certificate in place of the fixture's, and calls it over
// a real tunnel. The owner then appends in process, and the member gets
// the record pushed by its certificate.
func TestServer_OverMesh_CallsAndPushes(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	ctx := t.Context()
	id, err := tunnel.LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var m *mesh.Mesh
	f.srv.Close()
	srv, err := New(ctx, Options{Store: f.store, Key: f.key, Name: "control", Now: f.srv.o.Now, Log: slog.New(slog.DiscardHandler),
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
	defer srv.Close()
	f.srv = srv
	m = mesh.New(ctx, mesh.Config{Name: "control", Identity: id, Role: mesh.RoleControl, RPCs: srv.RPCs(), Log: slog.New(slog.DiscardHandler)})
	defer m.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = m.Listen(ctx, ln) }()

	memID, err := tunnel.LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan wire.CtlRecords, 8)
	member := mesh.New(ctx, mesh.Config{Name: "mel", Identity: memID, Role: mesh.RoleLaptop, Log: slog.New(slog.DiscardHandler),
		RPCs: map[string]mesh.RPC{wire.MCtlRecords: {From: []string{"control"}, Serve: func(_ context.Context, _ *tunnel.Peer, params json.RawMessage) (any, error) {
			var r wire.CtlRecords
			_ = strictJSON(params, &r)
			got <- r
			return nil, nil
		}}}})
	defer member.Close()
	member.AddLink(mesh.LinkSpec{Name: "control", Kind: "control", Fingerprint: id.Fingerprint, Addrs: []string{ln.Addr().String()}, Dial: true})
	mp, err := member.Session(ctx, "control")
	if err != nil {
		t.Fatal(err)
	}
	f.add(fpOwner, f.admin, trust.KindDeviceRevoke, trust.DeviceRevokeBody{ID: f.memDevID})
	k := mustKey(t)
	f.add(fpOwner, f.admin, trust.KindDeviceAdd, trust.DeviceAddBody{ID: mustID(t), Person: f.member, Key: k.Public(), TLS: memID.Fingerprint, Name: "mel-2"})

	info, err := (Client{C: mp}).Info(ctx, f.team)
	if err != nil || !info.Serves || info.KeyID != f.key.ID() {
		t.Fatalf("info over the mesh: %+v, %v", info, err)
	}
	if _, err := (Client{C: mp}).Cert(ctx, f.team, ""); err != nil {
		t.Fatalf("cert over the mesh: %v", err)
	}

	r := f.sign(f.admin, trust.KindMachineTags, trust.MachineTagsBody{Name: "devbox", Tags: []string{"gpu"}})
	if _, err := (Client{C: srv.Local(fpOwner, "olive")}).Append(ctx, r); err != nil {
		t.Fatal(err)
	}
	// Its own device.add may arrive first: pushes are best effort.
	for {
		select {
		case recs := <-got:
			if len(recs.Records) == 1 && recs.Records[0].Seq == r.Seq {
				return
			}
		case <-time.After(10 * time.Second):
			t.Fatal("no push")
		}
	}
}
