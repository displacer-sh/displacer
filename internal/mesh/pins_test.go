package mesh

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestFilePins_ForgetRebuilt_NewCertTakesName(t *testing.T) {
	t.Parallel()
	p := NewFilePins(filepath.Join(t.TempDir(), "pins.json"))
	if err := p.Pin("devbox", "old"); err != nil {
		t.Fatal(err)
	}
	if err := p.Pin("devbox", "new"); err == nil || !strings.Contains(err.Error(), "displacer hub forget devbox") {
		t.Fatalf("a rebuilt devbox: %v", err)
	}
	if ok, err := p.Forget("devbox"); !ok || err != nil {
		t.Fatalf("forget: %v %v", ok, err)
	}
	if err := p.Pin("devbox", "new"); err != nil {
		t.Fatalf("after forget: %v", err)
	}
	if ok, _ := p.Forget("pg"); ok {
		t.Error("forgot a name never pinned")
	}
}
