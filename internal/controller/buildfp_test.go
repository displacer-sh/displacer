package controller

import (
	"os"
	"path/filepath"
	"testing"

	"displacer.sh/displacer/internal/compose"
)

func TestFingerprintOf_BuildArgsAndTarget_ChangeIt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM busybox\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fp := func(b compose.Build) string {
		b.Context = dir
		p := testProject("api")
		p.Services["api"].Build = &b
		c := New(Deps{Project: p})
		return c.fingerprintOf("api", SpecFor(p, "demo", "api"))
	}
	plain := fp(compose.Build{})
	seen := map[string]string{plain: "plain"}
	for name, b := range map[string]compose.Build{
		"args":       {Args: map[string]string{"A": "one"}},
		"other args": {Args: map[string]string{"A": "two"}},
		"target":     {Target: "dev"},
	} {
		got := fp(b)
		if got == "" {
			t.Fatalf("%s: no fingerprint", name)
		}
		if prev, ok := seen[got]; ok {
			t.Errorf("%s fingerprints as %s does", name, prev)
		}
		seen[got] = name
	}
	if again := fp(compose.Build{}); again != plain {
		t.Errorf("plain build fingerprint moved: %s, then %s", plain, again)
	}
}
