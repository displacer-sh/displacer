package daemon

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/statefile"
)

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
