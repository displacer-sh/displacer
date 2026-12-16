package selfupdate

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// replaceExe puts a new file at path, as another process's update does.
func replaceExe(t *testing.T, path string, b []byte) {
	t.Helper()
	tmp := path + ".new"
	if err := os.WriteFile(tmp, b, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
}

func TestApply_BinaryReplacedByAnother_Refused(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.sign(t, f.signer)
	u := f.updater(t, f.ch.serve(t))
	p, err := u.Check(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	other := []byte("displacer 0.2.0 from the agent")
	replaceExe(t, f.exe, other)
	if err := u.Apply(t.Context(), p); !errors.Is(err, ErrExeReplaced) {
		t.Fatalf("Apply err = %v, want ErrExeReplaced", err)
	}
	if got, _ := os.ReadFile(f.exe); !bytes.Equal(got, other) {
		t.Fatalf("the other process's binary was overwritten: %q", got)
	}
	if _, err := os.Stat(f.exe + ".prev"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a .prev was kept: %v", err)
	}
	if st, _ := loadState(f.dir); st.Pending != nil {
		t.Fatalf("pending = %+v, want none", st.Pending)
	}
}

func TestWatchExe_Cases_CalledOnlyOnReplace(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		change func(t *testing.T, exe string)
		want   bool
	}{
		{"replaced", func(t *testing.T, exe string) { replaceExe(t, exe, []byte("new")) }, true},
		{"untouched", func(*testing.T, string) {}, false},
		{"removed", func(t *testing.T, exe string) { _ = os.Remove(exe) }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			exe := filepath.Join(t.TempDir(), "displacer")
			if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
				t.Fatal(err)
			}
			called := make(chan struct{}, 1)
			done := make(chan struct{})
			ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
			defer cancel()
			go func() {
				defer close(done)
				WatchExe(ctx, exe, 10*time.Millisecond, func() { called <- struct{}{} })
			}()
			time.Sleep(30 * time.Millisecond)
			tt.change(t, exe)
			<-done
			if got := len(called) == 1; got != tt.want {
				t.Fatalf("called = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCanReplace_Dir_WritableOrNot(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	exe := filepath.Join(dir, "displacer")
	if err := CanReplace(exe); err != nil {
		t.Fatalf("writable dir: %v", err)
	}
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if err := CanReplace(exe); err == nil {
		t.Fatal("read-only dir: no error")
	}
}
