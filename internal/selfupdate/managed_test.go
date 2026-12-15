package selfupdate

import (
	"os"
	"path/filepath"
	"testing"
)

func TestManagedBy_Marker_NamesManager(t *testing.T) {
	tests := []struct {
		name   string
		marker string // "" writes none
		want   string
	}{
		{"by hand", "", ""},
		{"apt", "apt\n", "apt"},
		{"first line only", " homebrew \nmore\n", "homebrew"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			exe := filepath.Join(root, "bin", "displacer")
			if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(exe, nil, 0o755); err != nil {
				t.Fatal(err)
			}
			if tt.marker != "" {
				m := filepath.Join(root, "share", "displacer", "managed-by")
				if err := os.MkdirAll(filepath.Dir(m), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(m, []byte(tt.marker), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if got := ManagedBy(exe); got != tt.want {
				t.Errorf("ManagedBy = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestManagedBy_Symlink_FollowsToKeg(t *testing.T) {
	root := t.TempDir()
	keg := filepath.Join(root, "Cellar", "displacer", "1.0.0")
	exe := filepath.Join(keg, "bin", "displacer")
	for _, d := range []string{filepath.Dir(exe), filepath.Join(keg, "share", "displacer"), filepath.Join(root, "bin")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(keg, "share", "displacer", "managed-by"), []byte("homebrew\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "bin", "displacer")
	if err := os.Symlink(exe, link); err != nil {
		t.Fatal(err)
	}
	if got := ManagedBy(link); got != "homebrew" {
		t.Errorf("ManagedBy = %q, want homebrew", got)
	}
}
