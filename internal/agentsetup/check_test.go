package agentsetup

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheck_BeforeAndAfterApply_ReportsWhatIsMissing(t *testing.T) {
	root := t.TempDir()
	proj := filepath.Join(root, "app")
	for _, d := range []string{filepath.Join(root, ".git"), proj} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	st, err := Check(proj)
	if err != nil || st.MCP || st.Hook || st.Notes || st.Done() {
		t.Fatalf("fresh repo: %+v, %v", st, err)
	}
	r, p := FindRoot(proj)
	if _, err := Apply(Options{Root: r, ProjectDir: p}); err != nil {
		t.Fatal(err)
	}
	if st, err := Check(proj); err != nil || !st.Done() {
		t.Errorf("after Apply: %+v, %v", st, err)
	}
}
