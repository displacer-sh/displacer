package daemon

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/statefile"
)

// TestWait_ComposeDoesntLoad_StaysRegistered is a project whose compose
// file is there but refused (an attribute displacer doesn't run): it stays
// in projects.json so it comes back once the file loads, while one whose
// file is gone is let go.
func TestWait_ComposeDoesntLoad_StaysRegistered(t *testing.T) {
	d := testDaemon(t)
	dir := t.TempDir()
	broken := filepath.Join(dir, "compose.yaml")
	if err := os.WriteFile(broken, []byte("services:\n  a:\n    image: x\n    container_name: fixed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(dir, "gone", "compose.yaml")
	d.wait(registration{File: broken, Remote: "devbox"}, errors.New("refused"))
	d.wait(registration{File: gone}, errors.New("no file"))
	d.projects["a"] = &project{file: "/a/compose.yaml", state: "up"}
	d.saveRegistry() // any later save, as when another project changes
	rs := d.loadRegistry()
	if len(rs) != 2 || rs[0].File != "/a/compose.yaml" || rs[1].File != broken || rs[1].Remote != "devbox" {
		t.Fatalf("registry = %+v, want /a and the unloadable one", rs)
	}
}

func TestLoadRegistry_BareListFromBeforeVersions_ReadsAndIsRewrittenAsVersion2(t *testing.T) {
	d := testDaemon(t)
	old := `[{"file": "/a/compose.yaml"}, {"file": "/b/compose.yaml", "remote": "devbox"}]`
	if err := os.WriteFile(d.cfg.RegistryPath(), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	rs := d.loadRegistry()
	if len(rs) != 2 || rs[1].Remote != "devbox" {
		t.Fatalf("loaded %+v", rs)
	}
	d.projects["a"] = &project{file: "/a/compose.yaml", state: "up"}
	d.saveRegistry()
	b, _ := os.ReadFile(d.cfg.RegistryPath())
	var f registryFile
	if err := json.Unmarshal(b, &f); err != nil || len(f.Projects) != 1 || f.Projects[0].File != "/a/compose.yaml" {
		t.Fatalf("saved %s (%v)", b, err)
	}
	if v, err := registryFormat.Version(b); err != nil || v != 2 {
		t.Fatalf("version = %d %v", v, err)
	}
}

func TestSaveRegistry_NewerFile_LeftAsItWas(t *testing.T) {
	d := testDaemon(t)
	newer := `{"version": 8, "projects": [{"file": "/z/compose.yaml"}], "groups": []}`
	if err := os.WriteFile(d.cfg.RegistryPath(), []byte(newer), 0o600); err != nil {
		t.Fatal(err)
	}
	if rs := d.loadRegistry(); len(rs) != 0 {
		t.Fatalf("read a newer file: %+v", rs)
	}
	d.projects["a"] = &project{file: "/a/compose.yaml", state: "up"}
	d.saveRegistry()
	if b, _ := os.ReadFile(d.cfg.RegistryPath()); string(b) != newer {
		t.Fatalf("file changed: %s", b)
	}
	var tn *statefile.TooNewError
	if err := registryFormat.Check(d.cfg.RegistryPath()); err == nil || !strings.Contains(err.Error(), "upgrade displacer") || !errors.As(err, &tn) {
		t.Fatalf("check = %v", err)
	}
}
