package mesh

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"displacer.sh/displacer/internal/statefile"
)

func TestFilePins_FileWithoutVersion_KeepsPinsAndStaysReadableByOldBuilds(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "pins.json")
	if err := os.WriteFile(path, []byte(`{"devbox": "aa"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p := NewFilePins(path)
	if err := p.Pin("devbox", "bb"); err == nil {
		t.Fatal("an old pin was lost on load")
	}
	if err := p.Pin("pg", "cc"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	var old map[string]string // what a build before versions decodes it into
	if err := json.Unmarshal(b, &old); err != nil || old["devbox"] != "aa" || old["pg"] != "cc" {
		t.Fatalf("old reader: %v %v", err, old)
	}
	if fp, err := p.Fingerprint("pg"); err != nil || fp != "cc" {
		t.Fatalf("Fingerprint = %q %v", fp, err)
	}
	if v, err := statefile.StringMapV1.Version(b); err != nil || v != 1 || old["$version"] != "1" {
		t.Fatalf("version = %d %v in %s", v, err, b)
	}
}

func TestFilePins_NewerFile_RefusesToWrite(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "pins.json")
	newer := `{"$version": "5", "devbox": "aa"}`
	if err := os.WriteFile(path, []byte(newer), 0o600); err != nil {
		t.Fatal(err)
	}
	p := NewFilePins(path)
	var tn *statefile.TooNewError
	if err := p.Pin("pg", "cc"); !errors.As(err, &tn) {
		t.Fatalf("Pin err = %v", err)
	}
	if _, err := p.Forget("devbox"); !errors.As(err, &tn) {
		t.Fatalf("Forget err = %v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != newer {
		t.Fatalf("file changed: %s", b)
	}
}
