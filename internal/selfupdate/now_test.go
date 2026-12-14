package selfupdate

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"testing"
	"time"

	"displacer.sh/displacer/internal/release"
)

func TestNow_Asks_InstalledRefusedOrChecked(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		offered   string
		ask       release.Ask
		checkOnly bool
		pending   bool
		want      error // nil: a plan
		installed bool
	}{
		{"newer", "0.2.0", release.Ask{}, false, false, nil, true},
		{"newer, check only", "0.2.0", release.Ask{}, true, false, nil, false},
		{"the version asked for", "0.2.0", release.Ask{Version: "0.2.0"}, false, false, nil, true},
		{"a version the channel doesn't offer", "0.2.0", release.Ask{Version: "0.3.0"}, false, false, release.ErrNotOffered, false},
		{"current", "0.1.0", release.Ask{}, false, false, release.ErrUpToDate, false},
		{"a downgrade unasked", "0.0.9", release.Ask{}, false, false, release.ErrDowngrade, false},
		{"a downgrade allowed", "0.0.9", release.Ask{AllowDowngrade: true}, false, false, nil, true},
		{"below the team's minimum", "0.2.0", release.Ask{MinBuild: "0.3.0"}, false, false, release.ErrBelowMinBuild, false},
		{"an update still on trial", "0.2.0", release.Ask{}, false, true, ErrOnTrial, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			f.ch.binary = []byte("displacer " + tt.offered)
			f.m.Version = tt.offered
			f.m.Artifacts["linux-amd64"] = artifactFor(f.ch.binary)
			f.sign(t, f.signer)
			if tt.pending {
				st := State{Format: 1, Pending: &Pending{From: "0.0.5", To: "0.1.0", At: time.Now()}}
				if err := st.save(f.dir); err != nil {
					t.Fatal(err)
				}
			}
			u := f.updater(t, f.ch.serve(t))
			p, err := u.Now(t.Context(), tt.ask, tt.checkOnly)
			switch {
			case tt.want == nil && err != nil:
				t.Fatalf("Now: %v", err)
			case tt.want != nil && !errors.Is(err, tt.want):
				t.Fatalf("Now err = %v, want %v", err, tt.want)
			case tt.want != nil && p.Manifest.Version == "":
				t.Fatalf("a refusal with no release named: %v", err)
			}
			got, _ := os.ReadFile(f.exe)
			if tt.installed != !bytes.Equal(got, f.oldBinary) {
				t.Fatalf("exe = %q, want installed %v", got, tt.installed)
			}
			if s := u.Status(); !tt.pending && (s.Offered != tt.offered || s.Checked.IsZero()) {
				t.Fatalf("Status = %+v, want %s noted", s, tt.offered)
			}
		})
	}
}

func TestStatus_FailedCheck_SaysWhy(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	u := f.updater(t, f.ch.serve(t)) // nothing signed: the manifest is missing
	if _, err := u.Now(t.Context(), release.Ask{}, true); err == nil {
		t.Fatal("checked a channel with no manifest")
	}
	if s := u.Status(); s.Error == "" || s.Offered != "" || s.Newer {
		t.Fatalf("Status = %+v, want the failure", s)
	}
}

func artifactFor(bin []byte) release.Artifact {
	sum := sha256.Sum256(bin)
	return release.Artifact{URL: "displacer-new", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(bin))}
}
