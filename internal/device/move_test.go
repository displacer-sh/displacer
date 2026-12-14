package device

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"displacer.sh/displacer/internal/teamlog"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/wire"
)

// movableTeam is a team of one, with a machine and an environment, whose
// device reaches control planes over a mesh and records its pushes.
func movableTeam(t *testing.T) (*Device, *fakeMachine, *pushes, string) {
	t.Helper()
	p := newPushes()
	d, _ := meshDeviceAt(t, "olive-mbp", t.TempDir(), identity(t), p)
	if err := d.Create(t.Context(), CreateOptions{Name: "personal", Identity: "olive@acme.dev"}); err != nil {
		t.Fatal(err)
	}
	d.Start()
	f := newFakeMachine(t, "devbox", "code-1")
	f.add(t, d, "code-1", "env:dev")
	if _, err := d.SetEnv(t.Context(), EnvChange{Name: "dev", Set: map[string]string{"TOKEN": "s3cret"}}); err != nil {
		t.Fatal(err)
	}
	st, _ := d.State()
	keys := st.ControlKeys()
	if len(keys) != 1 {
		t.Fatalf("control keys %v", keys)
	}
	return d, f, p, keys[0].ID()
}

// machineView is the log a machine has: what it got when it was added,
// then what was pushed to it, applied in order to a teamlog.
func machineView(t *testing.T, f *fakeMachine, p *pushes) *trust.State {
	t.Helper()
	bySeq := map[uint64]trust.Record{}
	for _, r := range f.records() {
		bySeq[r.Seq] = r
	}
	p.mu.Lock()
	for _, v := range p.got[f.id.Fingerprint] {
		if cr, ok := v.(wire.CtlRecords); ok {
			for _, r := range cr.Records {
				bySeq[r.Seq] = r
			}
		}
	}
	p.mu.Unlock()
	l, err := teamlog.Open(filepath.Join(t.TempDir(), "log.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for seq := uint64(1); ; seq++ {
		r, ok := bySeq[seq]
		if !ok {
			break
		}
		if _, err := l.Add([]trust.Record{r}); err != nil {
			t.Fatalf("machine's log: %v", err)
		}
	}
	return l.State()
}

// checkMoved checks d's team now uses ref only, and that a second device
// can be invited and join through it.
func checkMoved(t *testing.T, d *Device, f *fakeMachine, p *pushes, ref ControlRef, oldKey string) {
	t.Helper()
	tf, _ := d.Team()
	if tf.Control != ref {
		t.Fatalf("control plane %+v; want %+v", tf.Control, ref)
	}
	if _, err := os.Stat(d.path(controlDir)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("embedded control plane's files kept: %v", err)
	}
	st, _ := d.State()
	keys := st.ControlKeys()
	if len(keys) != 1 || keys[0].ID() == oldKey {
		t.Fatalf("control keys %v; want only the new one", keys)
	}
	newKey := keys[0].ID()
	if cert, ok := d.Cert(); !ok || cert.Signer != newKey {
		t.Errorf("certificate %+v isn't from the new control plane", cert)
	}
	if v, err := d.EnvValues(t.Context(), "dev"); err != nil || v["TOKEN"] != "s3cret" {
		t.Errorf("env dev through the new control plane: %v", err)
	}
	head, _ := st.Head()
	p.waitFor(t, f.id.Fingerprint, func(v any) bool {
		cr, ok := v.(wire.CtlRecords)
		return ok && len(cr.Records) > 0 && cr.Records[len(cr.Records)-1].Seq == head
	})
	mv := machineView(t, f, p)
	if !mv.IsControlKey(newKey) || mv.IsControlKey(oldKey) {
		t.Errorf("machine's control keys %v; want %s only", mv.ControlKeys(), newKey)
	}

	inv, err := d.Invite(t.Context(), "mel@acme.dev", "Mel", "")
	if err != nil {
		t.Fatalf("invite after the move: %v", err)
	}
	mel := meshDevice(t, "mel-mbp")
	if _, err := mel.StartJoin(t.Context(), inv.Code, ref); err != nil {
		t.Fatal(err)
	}
	approveOne(t, d)
	if got := waitJoined(t, mel); got.Team != tf.Team {
		t.Errorf("mel joined %+v", got)
	}
	if _, err := mel.RenewCert(t.Context()); err != nil {
		t.Errorf("mel's certificate: %v", err)
	}
}

func TestMove_TeamOfOne_GrowsIntoTeam(t *testing.T) {
	t.Parallel()
	d, f, p, oldKey := movableTeam(t)
	ref := controlNode(t)
	if err := d.Move(t.Context(), ref); err != nil {
		t.Fatal(err)
	}
	checkMoved(t, d, f, p, ref, oldKey)
}

func TestMove_FailedHalfway_RetryFinishes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		prepare func(t *testing.T, d *Device, ref ControlRef)
		failAt  string
	}{
		{"remote has the first records", func(t *testing.T, d *Device, ref ControlRef) {
			c, err := d.callerFor(t.Context(), ref, nil)
			if err != nil {
				t.Fatal(err)
			}
			l, _ := d.teamLog()
			for _, r := range l.Since(0, 2) {
				if _, err := c.Append(t.Context(), r); err != nil {
					t.Fatal(err)
				}
			}
		}, ""},
		{"before the switch", nil, moveStepSwitch},
		{"after the switch", nil, moveStepFinish},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			d, f, p, oldKey := movableTeam(t)
			ref := controlNode(t)
			if tt.prepare != nil {
				tt.prepare(t, d, ref)
			}
			if tt.failAt != "" {
				broke := errors.New("broke")
				d.moveHook = func(step string) error {
					if step == tt.failAt {
						return broke
					}
					return nil
				}
				if err := d.Move(t.Context(), ref); !errors.Is(err, broke) {
					t.Fatalf("Move = %v; want it to fail at %s", err, tt.failAt)
				}
				if _, err := d.RenewCert(t.Context()); err != nil {
					t.Errorf("certificate after a failed move: %v", err)
				}
				d.moveHook = nil
			}
			if err := d.Move(t.Context(), ref); err != nil {
				t.Fatal(err)
			}
			checkMoved(t, d, f, p, ref, oldKey)
		})
	}
}

func TestMove_NotMovable_Refused(t *testing.T) {
	t.Parallel()
	ref := controlNode(t)
	remote, _ := remoteTeam(t)
	mel := meshDevice(t, "mel-mbp")
	tests := []struct {
		name string
		d    *Device
		ref  ControlRef
	}{
		{"not in a team", mel, ref},
		{"no fingerprint", soloDevice(t, nil), ControlRef{Name: "c", Addr: "127.0.0.1:1"}},
		{"moved elsewhere already", remote, ref},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.d.Move(t.Context(), tt.ref); err == nil {
				t.Error("moved")
			}
		})
	}
}
