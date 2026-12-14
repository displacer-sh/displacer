package defaults

import (
	"errors"
	"os"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/statefile"
)

func TestRoles_FileWithoutVersion_LoadsAndGainsOneOnSave(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.MkdirAll(StateDir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rolesPath(dir), []byte(`{"gpu": "devbox"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := LoadRoles(dir)
	if err != nil || r["gpu"] != "devbox" || len(r) != 1 {
		t.Fatalf("LoadRoles = %v %v", r, err)
	}
	r["db"] = "pg"
	if err := SaveRoles(dir, r); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(rolesPath(dir))
	if !strings.Contains(string(b), `"$version": "1"`) {
		t.Fatalf("no version: %s", b)
	}
	if again, err := LoadRoles(dir); err != nil || len(again) != 2 || again["db"] != "pg" {
		t.Fatalf("reload = %v %v", again, err)
	}
}

func TestRoles_NewerFile_RefusesToLoadOrOverwrite(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.MkdirAll(StateDir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	newer := `{"$version": "3", "gpu": "devbox"}`
	if err := os.WriteFile(rolesPath(dir), []byte(newer), 0o644); err != nil {
		t.Fatal(err)
	}
	var tn *statefile.TooNewError
	if _, err := LoadRoles(dir); !errors.As(err, &tn) {
		t.Fatalf("LoadRoles err = %v", err)
	}
	if err := SaveRoles(dir, Roles{"x": "y"}); !errors.As(err, &tn) {
		t.Fatalf("SaveRoles err = %v", err)
	}
	if b, _ := os.ReadFile(rolesPath(dir)); string(b) != newer {
		t.Fatalf("file changed: %s", b)
	}
}
