package instance

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestSanitize_BranchNames_SafeInstanceNames(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"feat/login":     "feat-login",
		"Fix_Auth--bug":  "fix-auth-bug",
		"claude/wt-1234": "claude-wt-1234",
		"--x--":          "x",
		"a.b.c":          "a-b-c",
		"日本":             "",
		"averyveryveryveryveryveryveryverylongbranchname": "averyveryveryveryveryveryveryverylongbra",
	} {
		if got := Sanitize(in); got != want {
			t.Errorf("Sanitize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestResolve_MainAndWorktree_BaseAndOverlay(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	main := filepath.Join(root, "repo")
	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.MkdirAll(filepath.Join(main, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(main, "app", "compose.yaml"), []byte("services: {web: {image: nginx}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(main, "init", "-q", "-b", "main")
	run(main, "add", ".")
	run(main, "commit", "-q", "-m", "init")
	wt := filepath.Join(root, "elsewhere", "wt1")
	run(main, "worktree", "add", "-q", "-b", "feat/Login", wt)

	base, _, err := Resolve(filepath.Join(main, "app", "compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if base.IsOverlay() || base.Project != "app" || base.ID() != "app" {
		t.Errorf("base = %+v", base)
	}

	ov, proj, err := Resolve(filepath.Join(wt, "app", "compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !ov.IsOverlay() || ov.Project != "app" || ov.Instance != "feat-login" || ov.ID() != "app.feat-login" {
		t.Errorf("overlay = %+v", ov)
	}
	if proj.Name != "app" {
		t.Errorf("overlay project name = %q, want the base's", proj.Name)
	}
	if ov.BaseFile != base.File {
		t.Errorf("overlay BaseFile = %q, want %q", ov.BaseFile, base.File)
	}

	files, err := OverlayFiles(base.File)
	if err != nil || len(files) != 1 || files[0] != ov.File {
		t.Errorf("OverlayFiles = %v, %v; want [%s]", files, err, ov.File)
	}
	if files, _ := OverlayFiles(ov.File); len(files) != 0 {
		t.Errorf("OverlayFiles from a worktree = %v, want none", files)
	}

	plain := t.TempDir()
	os.WriteFile(filepath.Join(plain, "compose.yaml"), []byte("name: solo\nservices: {web: {image: nginx}}\n"), 0o644)
	solo, _, err := Resolve(filepath.Join(plain, "compose.yaml"))
	if err != nil || solo.IsOverlay() || solo.Project != "solo" {
		t.Errorf("standalone = %+v, %v", solo, err)
	}
}

func TestIdentity_Hostname_BaseAndOverlay(t *testing.T) {
	t.Parallel()
	tests := []struct {
		id   Identity
		svc  string
		want string
	}{
		{Identity{Project: "demo"}, "api", "api.demo.localhost"},
		{Identity{Project: "demo", Instance: "feat-login"}, "api", "api.feat-login.demo.localhost"},
		{Identity{Project: "my_app"}, "Web_UI", "web-ui.my-app.localhost"},
		{Identity{Project: "demo"}, "svc.v2", "svc-v2.demo.localhost"},
	}
	for _, tt := range tests {
		if got := tt.id.Hostname(tt.svc); got != tt.want {
			t.Errorf("%+v.Hostname(%q) = %q, want %q", tt.id, tt.svc, got, tt.want)
		}
	}
}
