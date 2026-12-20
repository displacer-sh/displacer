package controller

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"displacer.sh/displacer/internal/compose"
)

// detectRepo makes a base checkout and a worktree of it with one built
// service, and an overlay controller over them that only detects.
func detectRepo(t *testing.T, slots chan struct{}) (*Controller, string) {
	t.Helper()
	root := t.TempDir()
	mainDir, wt := filepath.Join(root, "main"), filepath.Join(root, "wt")
	put := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	put(filepath.Join(mainDir, "compose.yaml"), "name: demo\nservices:\n  api:\n    build: ./api\n")
	put(filepath.Join(mainDir, "api", "Dockerfile"), "FROM scratch\n")
	git(mainDir, "init", "-q", "-b", "main")
	git(mainDir, "add", ".")
	git(mainDir, "commit", "-qm", "init")
	git(mainDir, "worktree", "add", "-q", "-b", "feat", wt)
	load := func(dir string) *compose.Project {
		t.Helper()
		p, err := compose.Load(filepath.Join(dir, "compose.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	return &Controller{proj: load(wt), base: &Controller{proj: load(mainDir)}, detectSlots: slots}, wt
}

func TestDetectRecent_WithinReuse_KeepsReportUntilDetect(t *testing.T) {
	t.Parallel()
	c, wt := detectRepo(t, make(chan struct{}, 1))
	ctx := t.Context()
	r, err := c.detectRecent(ctx)
	if err != nil || len(r.Changed()) != 0 {
		t.Fatalf("first detection: changed %v, err %v", r.Changed(), err)
	}
	if err := os.WriteFile(filepath.Join(wt, "api", "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r, _ := c.detectRecent(ctx); len(r.Changed()) != 0 {
		t.Errorf("a recent report was not reused: changed %v", r.Changed())
	}
	if r, err := c.detect(ctx); err != nil || len(r.Changed()) != 1 {
		t.Fatalf("detect did not see the edit: changed %v, err %v", r.Changed(), err)
	}
	if r, _ := c.detectRecent(ctx); len(r.Changed()) != 1 {
		t.Errorf("detectRecent did not show detect's report: changed %v", r.Changed())
	}
	c.changes.mu.Lock()
	c.changes.at = time.Now().Add(-detectReuse)
	c.changes.mu.Unlock()
	if err := os.Remove(filepath.Join(wt, "api", "main.go")); err != nil {
		t.Fatal(err)
	}
	if r, _ := c.detectRecent(ctx); len(r.Changed()) != 0 {
		t.Errorf("an old report was reused: changed %v", r.Changed())
	}
}

func TestDetectRecent_NoSlotInTime_ShowsLastReport(t *testing.T) {
	t.Parallel()
	slots := make(chan struct{}, 1)
	c, wt := detectRepo(t, slots)
	if _, err := c.detect(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "api", "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c.changes.mu.Lock()
	c.changes.at = time.Now().Add(-detectReuse)
	c.changes.mu.Unlock()
	slots <- struct{}{} // every slot taken
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	r, err := c.detectRecent(ctx)
	if err != nil || len(r.Changed()) != 0 {
		t.Errorf("with no slot: changed %v, err %v; want the last report", r.Changed(), err)
	}
	<-slots
	if r, err := c.detectRecent(t.Context()); err != nil || len(r.Changed()) != 1 {
		t.Errorf("with a slot free: changed %v, err %v", r.Changed(), err)
	}
}
