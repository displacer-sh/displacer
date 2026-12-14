package kube

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReplacedBook_FirstFormatList_ReadAndRewrittenWithVersion(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "replaced-builds.json")
	first := `[{"prefix": "ghcr.io/acme", "repo": "ghcr.io/acme/api", "digest": "sha256:aa", "at": "2026-01-02T03:04:05Z"}]`
	if err := os.WriteFile(path, []byte(first), 0o600); err != nil {
		t.Fatal(err)
	}
	b := &replacedBook{path: path}
	b.load()
	if len(b.builds) != 1 || b.builds[0].Digest != "sha256:aa" {
		t.Fatalf("builds = %+v", b.builds)
	}
	if err := b.save(); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), `"version": 1`) || !strings.Contains(string(raw), "sha256:aa") {
		t.Fatalf("saved %s", raw)
	}
	again := &replacedBook{path: path}
	again.load()
	if len(again.builds) != 1 {
		t.Fatalf("reload = %+v", again.builds)
	}
}

func TestReplacedBook_NewerFile_NotOverwritten(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "replaced-builds.json")
	newer := `{"version": 3, "replaced": [], "pushed": []}`
	if err := os.WriteFile(path, []byte(newer), 0o600); err != nil {
		t.Fatal(err)
	}
	b := &replacedBook{path: path}
	b.load()
	err := b.add(replacedBuild{Prefix: "p", Repo: "r", Digest: "d"})
	if err == nil || !strings.Contains(err.Error(), "upgrade displacer") {
		t.Fatalf("add err = %v", err)
	}
	if raw, _ := os.ReadFile(path); string(raw) != newer {
		t.Fatalf("file changed: %s", raw)
	}
}
