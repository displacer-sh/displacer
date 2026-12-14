package daemon

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/pairing"
	"displacer.sh/displacer/internal/tunnel"
)

// teamDaemon is a daemon with a device and a mesh, serving its socket.
func teamDaemon(t *testing.T) *Client {
	t.Helper()
	dir, err := os.MkdirTemp("", "rt") // short: a socket path has a length limit
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	d := testDaemon(t)
	d.cfg.Dir, d.nodeName, d.pairs = dir, "laptop", pairing.NewStore(dir)
	d.cfg.Daemon.ConnectTimeout = 2 * time.Second
	if d.identity, err = tunnel.LoadOrCreateIdentity(IdentityDir(dir)); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	d.ctx, d.stop = ctx, cancel
	if err := d.openDevice(ctx); err != nil {
		t.Fatal(err)
	}
	d.mesh = mesh.New(ctx, mesh.Config{Name: "laptop", Identity: d.identity, Role: mesh.RoleLaptop, RPCs: d.dev.RPCs(), Log: d.log})
	srv, err := d.serve()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close(); d.dev.Close(); d.mesh.Close(); cancel() })
	return NewClient(d.cfg.SocketPath())
}

func TestTeamAPI_SoloTeam_CreateEnvLeave(t *testing.T) {
	cl := teamDaemon(t)
	ctx := t.Context()
	if _, err := cl.Team(ctx); err == nil {
		t.Fatal("a team before one was made")
	}
	s, err := cl.TeamCreate(ctx, TeamCreateRequest{Name: "personal", Identity: "Olive@Acme.dev"})
	if err != nil {
		t.Fatal(err)
	}
	if s.Identity != "olive@acme.dev" || s.Role != "owner" || !s.Control.Embedded || !s.Root || s.People != 1 {
		t.Errorf("summary %+v", s)
	}
	if _, err := cl.SetEnv(ctx, EnvRequest{Name: "dev", Set: map[string]string{"TOKEN": "s3cret"}}); err != nil {
		t.Fatal(err)
	}
	hidden, err := cl.Env(ctx, "dev", false)
	if err != nil || len(hidden.Names) != 1 || hidden.Values != nil {
		t.Errorf("env without reveal: %+v, %v", hidden, err)
	}
	shown, err := cl.Env(ctx, "dev", true)
	if err != nil || shown.Values["TOKEN"] != "s3cret" {
		t.Errorf("env with reveal: %v", err)
	}
	if _, err := cl.Invite(ctx, InviteRequest{Identity: "mel@acme.dev"}); err == nil {
		t.Error("the open core's daemon took an invite")
	}
	ms, err := cl.Machines(ctx)
	if err != nil || len(ms) != 0 {
		t.Errorf("machines %+v, %v", ms, err)
	}
	if err := cl.TeamLeave(ctx, false); err != nil {
		t.Fatal(err)
	}
	if _, err := cl.Team(ctx); err == nil {
		t.Error("still in the team after leaving")
	}
}

func TestTeamAPI_Leave_LeavesMarkerAgainstTeamOfOne(t *testing.T) {
	cl := teamDaemon(t)
	ctx := t.Context()
	if _, err := cl.TeamCreate(ctx, TeamCreateRequest{Name: "personal", Identity: "olive@acme.dev"}); err != nil {
		t.Fatal(err)
	}
	if err := cl.TeamLeave(ctx, false); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(cl.sock)
	if _, err := os.Stat(filepath.Join(TeamDir(dir), leftMarker)); err != nil {
		t.Errorf("no marker: %v", err)
	}
	if _, err := cl.TeamCreate(ctx, TeamCreateRequest{Name: "again", Identity: "olive@acme.dev"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(TeamDir(dir), leftMarker)); !os.IsNotExist(err) {
		t.Errorf("marker kept after create: %v", err)
	}
}

func TestTeamAPI_LeaveNewCert_DeletesCertificate(t *testing.T) {
	cl := teamDaemon(t)
	ctx := t.Context()
	dir := filepath.Dir(cl.sock)
	if _, err := os.Stat(IdentityDir(dir)); err != nil {
		t.Fatalf("no certificate to start with: %v", err)
	}
	if err := cl.TeamLeave(ctx, true); err != nil { // not in a team: only the certificate
		t.Fatal(err)
	}
	if _, err := os.Stat(IdentityDir(dir)); !os.IsNotExist(err) {
		t.Errorf("certificate still there: %v", err)
	}
}
