package node

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivateList_BareMapFromBeforeVersions_ReadAndRewrittenAsVersion2(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private.json")
	old := `{"ghcr.io/acme/api:1": "2026-01-02T03:04:05Z"}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	_, c := newFakeDocker(t)
	rt := New(c, "devbox", nil, Options{Owned: true, PrivateImages: path})
	if !rt.isPrivate("ghcr.io/acme/api:1") {
		t.Fatal("an image on the old list was lost")
	}
	rt.markPrivate("ghcr.io/acme/web:2", true)
	b, _ := os.ReadFile(path)
	if v, err := privateFormat.Version(b); err != nil || v != 2 {
		t.Fatalf("version %d %v in %s", v, err, b)
	}
	again := New(c, "devbox", nil, Options{Owned: true, PrivateImages: path})
	if !again.isPrivate("ghcr.io/acme/api:1") || !again.isPrivate("ghcr.io/acme/web:2") {
		t.Fatal("the rewritten list lost an image")
	}
}

func TestPrivateList_NewerFile_NotOverwritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private.json")
	newer := `{"version": 6, "images": {}}`
	if err := os.WriteFile(path, []byte(newer), 0o600); err != nil {
		t.Fatal(err)
	}
	_, c := newFakeDocker(t)
	rt := New(c, "devbox", nil, Options{Owned: true, PrivateImages: path})
	rt.markPrivate("ghcr.io/acme/web:2", true)
	if b, _ := os.ReadFile(path); string(b) != newer {
		t.Fatalf("file changed: %s", b)
	}
	if err := privateFormat.Check(path); err == nil || !strings.Contains(err.Error(), "upgrade displacer") {
		t.Fatalf("check = %v", err)
	}
}
