package selfupdate

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// installed is an exe swapped to 0.2.0 with 0.1.0 kept at prev, and the
// update pending, as Apply leaves it.
func installed(t *testing.T) (dir, exe string) {
	t.Helper()
	dir, bin := t.TempDir(), t.TempDir()
	exe = filepath.Join(bin, "displacer")
	if err := os.WriteFile(exe, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe+".prev", []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	st := State{Format: 1, Pending: &Pending{From: "0.1.0", To: "0.2.0", Exe: exe, Prev: exe + ".prev", At: time.Now()}}
	if err := st.save(dir); err != nil {
		t.Fatal(err)
	}
	return dir, exe
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return "<missing>"
	}
	return string(b)
}

func TestStartup_HealthyNewBuild_ConfirmedAndPrevRemoved(t *testing.T) {
	t.Parallel()
	dir, exe := installed(t)
	trial, err := Startup(dir, "0.2.0", slog.New(slog.DiscardHandler))
	if err != nil || trial == nil {
		t.Fatalf("Startup = %v, %v; want a trial", trial, err)
	}
	if err := trial.Confirm(); err != nil {
		t.Fatal(err)
	}
	if st, _ := loadState(dir); st.Pending != nil {
		t.Fatalf("still pending: %+v", st.Pending)
	}
	if got := read(t, exe+".prev"); got != "<missing>" {
		t.Fatalf("prev = %q, want it removed", got)
	}
	if got := read(t, exe); got != "new" {
		t.Fatalf("exe = %q", got)
	}
}

func TestStartup_NewBuildKeepsFailing_RolledBackAndMarkedBad(t *testing.T) {
	t.Parallel()
	dir, exe := installed(t)
	log := slog.New(slog.DiscardHandler)
	for i := range MaxAttempts { // each start that never confirms
		if _, err := Startup(dir, "0.2.0", log); err != nil {
			t.Fatalf("start %d: %v", i+1, err)
		}
	}
	_, err := Startup(dir, "0.2.0", log)
	if !errors.Is(err, ErrRolledBack) {
		t.Fatalf("Startup = %v, want ErrRolledBack", err)
	}
	if got := read(t, exe); got != "old" {
		t.Fatalf("exe = %q, want the old binary back", got)
	}
	st, _ := loadState(dir)
	if st.Pending != nil || len(st.Bad) != 1 || st.Bad[0] != "0.2.0" {
		t.Fatalf("state = %+v, want 0.2.0 bad and nothing pending", st)
	}
	// The old build starting next finds nothing to do.
	if trial, err := Startup(dir, "0.1.0", log); trial != nil || err != nil {
		t.Fatalf("old build's Startup = %v, %v", trial, err)
	}
}

func TestStartup_OtherBuild_PendingDropped(t *testing.T) {
	t.Parallel()
	dir, exe := installed(t)
	if trial, err := Startup(dir, "0.3.0", slog.New(slog.DiscardHandler)); trial != nil || err != nil {
		t.Fatalf("Startup = %v, %v", trial, err)
	}
	if st, _ := loadState(dir); st.Pending != nil || len(st.Bad) != 0 {
		t.Fatalf("state = %+v", st)
	}
	if got := read(t, exe+".prev"); got != "<missing>" {
		t.Fatalf("prev = %q, want it removed", got)
	}
}

func TestStartup_NewerStateFormat_Refused(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, stateFile), []byte(`{"format": 99}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Startup(dir, "0.2.0", slog.New(slog.DiscardHandler)); err == nil {
		t.Fatal("read a newer format")
	}
}
