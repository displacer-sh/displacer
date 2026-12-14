package pairing

import (
	"errors"
	"os"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/statefile"
)

func TestStoreHub_FileWithoutVersion_ReadsAndGainsOneOnSave(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := NewStore(dir)
	old := `{"name":"hub","addr":"h:7600","token":"t","fingerprint":"ab"}`
	if err := os.WriteFile(s.hubPath(), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	h, ok, err := s.Hub()
	if err != nil || !ok || h.Name != "hub" || h.Token != "t" {
		t.Fatalf("Hub = %+v %v %v", h, ok, err)
	}
	if err := s.SaveHub(h); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(s.hubPath())
	if !strings.Contains(string(b), `"version": 1`) {
		t.Fatalf("saved without a version: %s", b)
	}
}

func TestStoreHub_NewerFile_RefusesToReadOrOverwrite(t *testing.T) {
	t.Parallel()
	s := NewStore(t.TempDir())
	newer := `{"version": 9, "name":"hub","addr":"h:7600","token":"t","fingerprint":"ab","extra":1}`
	if err := os.WriteFile(s.hubPath(), []byte(newer), 0o600); err != nil {
		t.Fatal(err)
	}
	var tn *statefile.TooNewError
	if _, _, err := s.Hub(); !errors.As(err, &tn) {
		t.Fatalf("Hub err = %v", err)
	}
	if err := s.SaveHub(Hub{Name: "mine"}); !errors.As(err, &tn) {
		t.Fatalf("SaveHub err = %v", err)
	}
	if b, _ := os.ReadFile(s.hubPath()); string(b) != newer {
		t.Fatalf("file changed: %s", b)
	}
}
