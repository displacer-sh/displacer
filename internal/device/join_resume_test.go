package device

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// approveOne approves the one request waiting in admin's team.
func approveOne(t *testing.T, admin *Device) {
	t.Helper()
	pending, err := admin.Pending(t.Context())
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending %+v, %v; want one", pending, err)
	}
	if _, err := admin.Approve(t.Context(), pending[0].ID, nil); err != nil {
		t.Fatal(err)
	}
}

func waitJoined(t *testing.T, d *Device) TeamFile {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	tf, err := d.WaitJoin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return tf
}

// remoteTeam is an admin whose team's control plane is a standalone one.
func remoteTeam(t *testing.T) (*Device, ControlRef) {
	t.Helper()
	ref := controlNode(t)
	admin := meshDevice(t, "olive-mbp")
	if err := admin.Create(t.Context(), CreateOptions{Name: "Acme", Identity: "olive@acme.dev", Control: &ref}); err != nil {
		t.Fatal(err)
	}
	return admin, ref
}

func TestStartJoin_Restart_ResumesWaiting(t *testing.T) {
	t.Parallel()
	admin, ref := remoteTeam(t)
	inv, err := admin.Invite(t.Context(), "mel@acme.dev", "", "")
	if err != nil {
		t.Fatal(err)
	}
	dir, id := t.TempDir(), identity(t)
	mel, closeMel := meshDeviceAt(t, "mel-mbp", dir, id, nil)
	req, err := mel.StartJoin(t.Context(), inv.Code, ref)
	if err != nil {
		t.Fatal(err)
	}
	closeMel()
	if fi, err := os.Stat(filepath.Join(dir, joinFile)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("join.json after a restart: %v, %v", fi, err)
	}

	mel, _ = meshDeviceAt(t, "mel-mbp", dir, id, nil)
	got, ok := mel.PendingJoin()
	if !ok || got.ID != req.ID || got.Team != req.Team || got.Control != ref {
		t.Fatalf("PendingJoin() = %+v, %v; want %+v", got, ok, req)
	}
	mel.Start()
	approveOne(t, admin)
	if tf := waitJoined(t, mel); tf.Team != req.Team {
		t.Errorf("joined %+v", tf)
	}
	if _, err := os.Stat(filepath.Join(dir, joinFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("join.json kept after the join: %v", err)
	}
}

func TestLeave_PendingJoin_Cancelled(t *testing.T) {
	t.Parallel()
	admin, ref := remoteTeam(t)
	inv, err := admin.Invite(t.Context(), "mel@acme.dev", "", "")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	mel, _ := meshDeviceAt(t, "mel-mbp", dir, identity(t), nil)
	if _, err := mel.StartJoin(t.Context(), inv.Code, ref); err != nil {
		t.Fatal(err)
	}
	if err := mel.Leave(); err != nil {
		t.Fatal(err)
	}
	if _, ok := mel.PendingJoin(); ok {
		t.Error("join still pending after leave")
	}
	if _, err := os.Stat(filepath.Join(dir, joinFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("join.json kept after leave: %v", err)
	}
	if _, err := mel.WaitJoin(t.Context()); err == nil {
		t.Error("WaitJoin found a join after leave")
	}
}

func TestStartJoin_TeamOfOne_LeftOnlyIfUntouched(t *testing.T) {
	t.Parallel()
	admin, ref := remoteTeam(t)
	tests := []struct {
		name    string
		use     func(*Device) error
		joinsOK bool
	}{
		{"untouched", func(*Device) error { return nil }, true},
		{"policy changed", func(d *Device) error { return d.SetPolicy(t.Context(), "grants: []\n") }, false},
		{"environment set", func(d *Device) error {
			_, err := d.SetEnv(t.Context(), EnvChange{Name: "dev", Set: map[string]string{"A": "1"}})
			return err
		}, false},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			identity := []string{"a@acme.dev", "b@acme.dev", "c@acme.dev"}[i]
			inv, err := admin.Invite(t.Context(), identity, "", "")
			if err != nil {
				t.Fatal(err)
			}
			d := meshDevice(t, "laptop-"+tt.name[:3])
			if err := d.Create(t.Context(), CreateOptions{Name: "personal", Identity: identity}); err != nil {
				t.Fatal(err)
			}
			if err := tt.use(d); err != nil {
				t.Fatal(err)
			}
			req, err := d.StartJoin(t.Context(), inv.Code, ref)
			if !tt.joinsOK {
				if !errors.Is(err, ErrInTeam) {
					t.Fatalf("StartJoin = %v; want ErrInTeam", err)
				}
				if s, err := d.Summary(); err != nil || s.Name != "personal" {
					t.Errorf("team after a refused join: %+v, %v", s, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if req.Left != "personal" {
				t.Errorf("Left = %q; want personal", req.Left)
			}
			approveOne(t, admin)
			if tf := waitJoined(t, d); tf.Team == "" || tf.Control.Embedded {
				t.Errorf("joined %+v", tf)
			}
		})
	}
}
