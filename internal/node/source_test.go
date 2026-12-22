package node

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/sourcefs"
	"displacer.sh/displacer/internal/srcsync"
	"displacer.sh/displacer/internal/wire"
)

// dirHelpers is an engine whose source helper is displacer-source run in
// this process on a directory, so a test runs srcsync against what an
// agent does, through the node's own requests, without a link or Docker.
type dirHelpers struct {
	dir, marks string
}

func (d dirHelpers) SourceExec(_ context.Context, _, _ string, _ map[string]string, args []string, stdin io.Reader, stdout io.Writer) error {
	args = slices.Clone(args[1:]) // past the program's name
	args[0] = d.dir
	if stdin == nil {
		stdin = strings.NewReader("")
	}
	var stderr bytes.Buffer
	if code := (sourcefs.Helper{MarkDir: d.marks}).Main(args, stdin, stdout, &stderr); code != 0 {
		return fmt.Errorf("displacer-source exited %d: %s", code, stderr.String())
	}
	return nil
}

func (d dirHelpers) OwnSource(ctx context.Context, scope, volume string, labels map[string]string, _, _ string) error {
	args := sourcefs.Args("/v", "own", strconv.Itoa(os.Getuid()), strconv.Itoa(os.Getgid()))
	return d.SourceExec(ctx, scope, volume, labels, args, nil, io.Discard)
}

// dirRemote is a copy in a directory, as srcsync's Remote.
type dirRemote struct {
	dir string
	src sourceExec
}

func newDirRemote(t *testing.T) *dirRemote {
	dir := t.TempDir()
	return &dirRemote{dir: dir, src: sourceExec{sh: dirHelpers{dir: dir, marks: t.TempDir()}}}
}

func (d *dirRemote) Put(ctx context.Context, archive io.Reader, del []string) (wire.SourceWritten, error) {
	return d.src.put(ctx, archive, del)
}

func (d *dirRemote) List(ctx context.Context, skip []string) ([]wire.SourceEntry, error) {
	var buf bytes.Buffer
	if err := d.src.run(ctx, "list", sourcefs.Request{Skip: skip}, nil, &buf); err != nil {
		return nil, err
	}
	var out []wire.SourceEntry
	dec := json.NewDecoder(&buf)
	for dec.More() {
		var e wire.SourceEntry
		if err := dec.Decode(&e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

func (d *dirRemote) Get(ctx context.Context, paths []string, w io.Writer) error {
	return d.src.run(ctx, "get", sourcefs.Request{Paths: paths}, nil, w)
}

// checkout makes a git checkout with files, committing the ones named in
// commit, and a .gitignore that ignores coverage/ and *.log.
func checkout(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init", "-q")
	files[".gitignore"] = "coverage/\n*.log\n"
	for p, body := range files {
		write(t, dir, p, body)
	}
	run("add", "-A")
	run("commit", "-q", "-m", "first")
	return dir
}

func write(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, dir, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		return "<missing>"
	}
	return string(b)
}

func TestReplica_Sync_CopiesWhatGitSees(t *testing.T) {
	src := checkout(t, map[string]string{"main.go": "package main", "pkg/a.go": "package pkg"})
	write(t, src, "new.go", "untracked, not ignored")
	write(t, src, "debug.log", "ignored")
	write(t, src, "coverage/out.html", "ignored")
	remote := newDirRemote(t)
	r := srcsync.New(src, remote, "")
	res, err := r.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Sent != 4 { // main.go, pkg/a.go, new.go, .gitignore
		t.Errorf("sent %d files, want 4", res.Sent)
	}
	for rel, want := range map[string]string{"main.go": "package main", "pkg/a.go": "package pkg", "new.go": "untracked, not ignored",
		"debug.log": "<missing>", "coverage/out.html": "<missing>"} {
		if got := read(t, remote.dir, rel); got != want {
			t.Errorf("copy's %s = %q, want %q", rel, got, want)
		}
	}

	// Nothing changed: the next sync sends nothing.
	if res, err = r.Sync(context.Background()); err != nil || res.Sent+res.Deleted != 0 {
		t.Fatalf("second sync sent %+v, %v; want nothing", res, err)
	}

	// An edit and a removal go on the next sync.
	write(t, src, "main.go", "package main // edited")
	if err := os.Remove(filepath.Join(src, "pkg/a.go")); err != nil {
		t.Fatal(err)
	}
	if res, err = r.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if res.Sent != 1 || res.Deleted != 1 {
		t.Errorf("sync after an edit and a removal = %+v, want 1 sent and 1 deleted", res)
	}
	if got := read(t, remote.dir, "main.go"); got != "package main // edited" {
		t.Errorf("copy's main.go = %q", got)
	}
	if _, err := os.Stat(filepath.Join(remote.dir, "pkg")); !os.IsNotExist(err) {
		t.Errorf("pkg/ left in the copy after its only file went: %v", err)
	}
}

// Every run sees what was saved before it: a save, a sync and a read of
// the copy, many times over, never reads the old content.
func TestReplica_Sync_FenceNeverServesOldContent(t *testing.T) {
	src := checkout(t, map[string]string{"snap.txt": "0"})
	remote := newDirRemote(t)
	r := srcsync.New(src, remote, "")
	for i := range 300 {
		want := fmt.Sprintf("save %d", i)
		write(t, src, "snap.txt", want)
		if _, err := r.Sync(context.Background()); err != nil {
			t.Fatal(err)
		}
		if got := read(t, remote.dir, "snap.txt"); got != want {
			t.Fatalf("run %d read %q from the copy, want %q", i, got, want)
		}
	}
}

func TestReplica_Return_BringsBackWhatGitWouldSee(t *testing.T) {
	src := checkout(t, map[string]string{"app.test.js": "test", "__snapshots__/app.snap": "old snap", "gone.txt": "x"})
	remote := newDirRemote(t)
	r := srcsync.New(src, remote, "")
	if _, err := r.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	// The run: updates a snapshot, writes a new one, removes a file, and
	// leaves output git ignores.
	write(t, remote.dir, "__snapshots__/app.snap", "new snap")
	write(t, remote.dir, "__snapshots__/other.snap", "added snap")
	write(t, remote.dir, "coverage/lcov.info", "ignored output")
	write(t, remote.dir, "node_modules/x/index.js", "dependency")
	if err := os.Remove(filepath.Join(remote.dir, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	back, err := r.Return(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(back.Written, []string{"__snapshots__/app.snap", "__snapshots__/other.snap"}) ||
		!slices.Equal(back.Deleted, []string{"gone.txt"}) || len(back.Beside) != 0 {
		t.Errorf("returned %+v", back)
	}
	for rel, want := range map[string]string{"__snapshots__/app.snap": "new snap", "__snapshots__/other.snap": "added snap",
		"gone.txt": "<missing>", "coverage/lcov.info": "<missing>", "node_modules/x/index.js": "<missing>"} {
		if got := read(t, src, rel); got != want {
			t.Errorf("checkout's %s = %q, want %q", rel, got, want)
		}
	}
	// What came back is in step: the next sync sends nothing, and a
	// second return brings nothing.
	if res, err := r.Sync(context.Background()); err != nil || res.Sent+res.Deleted != 0 {
		t.Errorf("sync after a return sent %+v, %v; want nothing", res, err)
	}
	if back, err := r.Return(context.Background()); err != nil || !back.Empty() {
		t.Errorf("second return = %+v, %v; want nothing", back, err)
	}
}

func TestReplica_Return_KeepsTheCheckoutsEditBesideTheRuns(t *testing.T) {
	src := checkout(t, map[string]string{"a.txt": "base"})
	remote := newDirRemote(t)
	r := srcsync.New(src, remote, "")
	if _, err := r.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	write(t, remote.dir, "a.txt", "the run's")
	write(t, src, "a.txt", "yours, during the run")
	back, err := r.Return(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(back.Beside, []string{"a.txt"}) || len(back.Written) != 0 {
		t.Errorf("returned %+v, want a.txt beside", back)
	}
	if got := read(t, src, "a.txt"); got != "yours, during the run" {
		t.Errorf("checkout's a.txt = %q, want yours kept", got)
	}
	if got := read(t, src, "a.txt"+srcsync.ReturnSuffix); got != "the run's" {
		t.Errorf("a.txt%s = %q, want the run's", srcsync.ReturnSuffix, got)
	}
	// The next sync sends yours: the checkout is the source of truth.
	if _, err := r.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := read(t, remote.dir, "a.txt"); got != "yours, during the run" {
		t.Errorf("copy's a.txt after sync = %q", got)
	}
}

func TestReplica_Sync_AfterRestartSendsOnlyWhatChanged(t *testing.T) {
	src := checkout(t, map[string]string{"a.txt": "a", "b.txt": "b", "c.txt": "c"})
	remote := newDirRemote(t)
	state := filepath.Join(t.TempDir(), "state.json")
	if _, err := srcsync.New(src, remote, state).Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	// While the daemon was down: the service changed b.txt, and c.txt was
	// removed from the checkout.
	write(t, remote.dir, "b.txt", "the service's")
	if err := os.Remove(filepath.Join(src, "c.txt")); err != nil {
		t.Fatal(err)
	}
	r := srcsync.New(src, remote, state)
	res, err := r.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Sent != 0 || res.Deleted != 1 {
		t.Errorf("sync after a restart = %+v, want nothing sent and c.txt removed", res)
	}
	if got := read(t, remote.dir, "b.txt"); got != "the service's" {
		t.Errorf("copy's b.txt = %q, want the service's change kept", got)
	}
	back, err := r.Return(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(back.Written, []string{"b.txt"}) {
		t.Errorf("return after a restart = %+v, want b.txt", back)
	}
}

func TestSourceTypes_MatchTheWire(t *testing.T) {
	pairs := []struct{ helper, wire any }{
		{sourcefs.Entry{Path: "a", Size: 1, MTime: 2, Mode: 3, Link: "b"}, &wire.SourceEntry{}},
		{sourcefs.Written{Files: 1, Bytes: 2, Deleted: 3}, &wire.SourceWritten{}},
	}
	for _, p := range pairs {
		b, _ := json.Marshal(p.helper)
		if err := json.Unmarshal(b, p.wire); err != nil {
			t.Fatal(err)
		}
		again, _ := json.Marshal(p.wire)
		if string(again) != string(b) {
			t.Errorf("%T reads as %s on the wire, want %s", p.helper, again, b)
		}
	}
	if sourcefs.ModeSymlink != wire.ModeSymlink {
		t.Error("sourcefs.ModeSymlink isn't wire.ModeSymlink")
	}
}
