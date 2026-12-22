package daemon

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// infoServer answers /v1/info on a socket with the projects set last.
type infoServer struct {
	mu       sync.Mutex
	projects []ProjectInfo
	asked    int
	later    []ProjectInfo // projects from the third time it's asked on
}

func (s *infoServer) client(t *testing.T) *Client {
	t.Helper()
	dir, err := os.MkdirTemp("", "rs") // short enough for a socket on macOS
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "d.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.asked++; s.asked > 2 && s.later != nil {
			s.projects = s.later
		}
		writeJSON(w, Info{Projects: s.projects}, nil)
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return NewClient(sock)
}

// nestedWorktree makes a repository with a project at its top and one in
// sub, and a worktree inside it, as coding agents do.
func nestedWorktree(t *testing.T) (main, wt string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	main = realDir(t.TempDir())
	for _, f := range []string{"compose.yaml", "sub/compose.yaml", "docs/a.md"} {
		p := filepath.Join(main, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("services: {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	wt = filepath.Join(main, ".claude", "worktrees", "feat")
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"}, {"add", "."},
		{"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "init"},
		{"worktree", "add", "-q", "-b", "feat", wt},
	} {
		if out, err := exec.Command("git", append([]string{"-C", main}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return main, wt
}

func TestResolveProject_Worktree_NeverTheBase(t *testing.T) {
	t.Parallel()
	main, wt := nestedWorktree(t)
	base := ProjectInfo{Name: "shop", Project: "shop", Instance: "base", Dir: main, File: filepath.Join(main, "compose.yaml"), State: "up"}
	overlay := ProjectInfo{Name: "shop.feat", Project: "shop", Instance: "feat", Dir: wt, File: filepath.Join(wt, "compose.yaml"), State: "up"}
	sub := ProjectInfo{Name: "sub", Project: "sub", Instance: "base", Dir: filepath.Join(main, "sub"), File: filepath.Join(main, "sub", "compose.yaml"), State: "up"}
	gone := base
	gone.File = filepath.Join(main, "other.yaml") // the worktree has none by that name
	tests := []struct {
		name     string
		projects []ProjectInfo
		dir      string
		want     string
		wantErr  string // in the WorktreeError
		missing  bool
	}{
		{name: "the main checkout is the base", projects: []ProjectInfo{base, overlay}, dir: filepath.Join(main, "docs"), want: "shop"},
		{name: "a worktree is its overlay", projects: []ProjectInfo{base, overlay}, dir: filepath.Join(wt, "docs"), want: "shop.feat"},
		{name: "a worktree with no overlay is an error", projects: []ProjectInfo{base}, dir: filepath.Join(wt, "docs"), wantErr: "no running overlay"},
		{name: "a project under the top", projects: []ProjectInfo{sub}, dir: filepath.Join(wt, "sub"), wantErr: "no running overlay"},
		{name: "a worktree without the compose file", projects: []ProjectInfo{gone}, dir: wt, wantErr: "no compose file", missing: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := (&infoServer{projects: tt.projects}).client(t).ResolveProject(t.Context(), tt.dir)
			var we *WorktreeError
			switch {
			case tt.wantErr == "" && err != nil:
				t.Fatal(err)
			case tt.wantErr != "" && (!errors.As(err, &we) || !strings.Contains(err.Error(), tt.wantErr) || we.Missing != tt.missing):
				t.Fatalf("err = %v, want a WorktreeError saying %q", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("project = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAwaitProject_OverlayStartsLater_WaitsForIt(t *testing.T) {
	t.Parallel()
	main, wt := nestedWorktree(t)
	base := ProjectInfo{Name: "shop", Project: "shop", Instance: "base", Dir: main, File: filepath.Join(main, "compose.yaml"), State: "up"}
	overlay := ProjectInfo{Name: "shop.feat", Project: "shop", Instance: "feat", Dir: wt, State: "up"}
	s := &infoServer{projects: []ProjectInfo{base}, later: []ProjectInfo{base, overlay}}
	got, err := s.client(t).AwaitProject(t.Context(), wt, 10*time.Second)
	if err != nil || got != "shop.feat" {
		t.Fatalf("got %q, %v", got, err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var we *WorktreeError
	if _, err := (&infoServer{projects: []ProjectInfo{base}}).client(t).AwaitProject(ctx, wt, 10*time.Millisecond); !errors.As(err, &we) {
		t.Errorf("err = %v, want a WorktreeError once the wait is over", err)
	}
}
