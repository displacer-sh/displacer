// Package datastoretest is the conformance suite every datastore engine
// passes against its real image. It starts the image in Docker, so it runs
// only when DISPLACER_DATASTORE_TEST is set (`make datastore-test`);
// otherwise each case is skipped.
package datastoretest

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"displacer.sh/displacer/internal/datastore"
	"displacer.sh/displacer/internal/dockerapi"
	"displacer.sh/displacer/internal/engine"
)

// Case is one engine on one image.
type Case struct {
	Engine datastore.Engine
	// Image is the image to run: pin a tag.
	Image string
	// Env is the container's environment: what a compose file would set.
	Env []string
	// ClientEnv is a client service's environment, for what Defaults
	// reads from the services that use the store (an access key, a topic
	// prefix).
	ClientEnv []string
	// Cmd, when set, replaces the image's command.
	Cmd []string
	// Port is the port clients use. Ports are more the Admin may Dial.
	Port  int
	Ports []int
	// Files are put in the container before it starts: path to content.
	// For servers that won't start without a config file.
	Files map[string]string
	// Ready, when set, is how long Wait may take: some servers are slow
	// to start. Default two minutes.
	Ready time.Duration
	// Seed puts data in the store whose ref is ref that Seen can find,
	// creating the store if it doesn't exist yet: the base's, on servers
	// that make none at start.
	Seed func(ctx context.Context, s datastore.Server, ref string) error
	// Seen reports whether the store whose ref is ref holds what Seed put
	// there. A broker's fresh store may hold the base's layout, never its
	// messages.
	Seen func(ctx context.Context, s datastore.Server, ref string) (bool, error)
	// Rewrites are client settings naming the base store as a compose
	// file would write them, and what Rewrite must make of each when the
	// worktree's ref is RewriteTo.
	Rewrites []Rewrite
	// RewriteTo is the worktree ref the Rewrites expect. Default: the
	// OverlayName of "feat-x", for engines whose ref is the name.
	RewriteTo string
}

// Rewrite is one client setting and what it must become.
type Rewrite struct{ In, Want string }

// Run starts c.Image and checks c.Engine against it.
func Run(t *testing.T, c Case) {
	t.Helper()
	checkStatic(t, c)
	if os.Getenv("DISPLACER_DATASTORE_TEST") == "" {
		t.Skip("DISPLACER_DATASTORE_TEST is unset: `make datastore-test` runs the real image")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	s := start(ctx, t, c)
	checkServer(ctx, t, c, s)
}

// checkStatic checks what an engine says about itself, with no server.
func checkStatic(t *testing.T, c Case) {
	t.Helper()
	e := c.Engine
	info := e.Info()
	if info.Name == "" || info.Title == "" || info.Kind == "" || info.Unit == "" {
		t.Fatalf("Info needs Name, Title, Kind and Unit: %+v", info)
	}
	if info.Name != strings.ToLower(info.Name) || strings.ContainsAny(info.Name, " _") {
		t.Errorf("Info.Name %q: lowercase, no spaces or underscores", info.Name)
	}
	if !slices.Contains(info.Images, datastore.ImageRepo(c.Image)) {
		t.Errorf("Info.Images %v doesn't match the tested image %s", info.Images, c.Image)
	}
	cfg := e.Defaults(envOf(c.Env), envOf(c.ClientEnv))
	if cfg.Name == "" {
		t.Fatalf("Defaults(%v, %v) has no store name", c.Env, c.ClientEnv)
	}
	if info.Port == 0 || len(info.Modes) == 0 || info.Can("") {
		t.Errorf("Info needs Port and Modes: %+v", info)
	}
	for _, m := range info.Modes {
		if m != datastore.ModeCopy && m != datastore.ModeFresh {
			t.Errorf("Info.Modes has %q: only copy and fresh", m)
		}
	}
	insts := []string{"feat-x", "Feat/X_2", "a", strings.Repeat("long-branch-", 30) + "a", strings.Repeat("long-branch-", 30) + "b"}
	seen := map[string]string{}
	for _, inst := range insts {
		n := e.OverlayName(cfg.Name, inst)
		if n == cfg.Name || n == "" {
			t.Errorf("OverlayName(%q, %q) = %q", cfg.Name, inst, n)
		}
		if n != e.OverlayName(cfg.Name, inst) {
			t.Errorf("OverlayName(%q, %q) isn't stable", cfg.Name, inst)
		}
		if other, dup := seen[n]; dup {
			t.Errorf("OverlayName gives %q for both %q and %q", n, other, inst)
		}
		seen[n] = inst
		if !e.Owns(cfg.Name, n) {
			t.Errorf("Owns(%q, %q) = false for OverlayName's own name", cfg.Name, n)
		}
	}
	if e.Owns(cfg.Name, cfg.Name) {
		t.Errorf("Owns(%q, the base itself) = true", cfg.Name)
	}
	if e.Owns(cfg.Name, "other") {
		t.Errorf("Owns(%q, %q) = true", cfg.Name, "other")
	}
	to := c.RewriteTo
	if to == "" {
		to = e.OverlayName(cfg.Name, "feat-x")
	}
	for _, r := range c.Rewrites {
		got, ok := e.Rewrite(r.In, cfg.Name, to)
		if !ok || got != r.Want {
			t.Errorf("Rewrite(%q, %q, %q) = %q, %v; want %q", r.In, cfg.Name, to, got, ok, r.Want)
		}
		if again, ok := e.Rewrite(got, cfg.Name, to); ok {
			t.Errorf("Rewrite rewrote its own output again: %q", again)
		}
	}
	if got, ok := e.Rewrite("https://example.com/"+cfg.Name, cfg.Name, to); ok {
		t.Errorf("Rewrite took an https URL it has no business with: %q", got)
	}
	for _, kv := range e.HostEnv(cfg, 15432, cfg.Name) {
		if k, _, ok := strings.Cut(kv, "="); !ok || k == "" || strings.ToUpper(k) != k {
			t.Errorf("HostEnv gives %q: want KEY=value", kv)
		}
	}
}

// checkServer runs the Admin against the running server.
func checkServer(ctx context.Context, t *testing.T, c Case, s datastore.Server) {
	t.Helper()
	e, a := c.Engine, c.Engine.Admin(s)
	base := s.Name
	if err := c.Seed(ctx, s, base); err != nil {
		t.Fatalf("Seed(%q): %v", base, err)
	}
	fresh, copied := e.OverlayName(base, "fresh"), e.OverlayName(base, "copied")

	fr := mustCreate(ctx, t, a, fresh, "")
	if again, err := a.Create(ctx, fresh, ""); err != nil || again.Ref != fr.Ref {
		t.Fatalf("Create(%q) again = %+v, %v; want ref %q", fresh, again, err, fr.Ref)
	}
	if ok, err := c.Seen(ctx, s, fr.Ref); err != nil || ok {
		t.Errorf("fresh store %q (ref %q): Seen = %v, %v; want false", fresh, fr.Ref, ok, err)
	}
	mustList(ctx, t, a, []string{base, fresh}, nil)

	if e.Info().Can(datastore.ModeCopy) {
		cp := mustCreate(ctx, t, a, copied, base)
		if cp.Ref == fr.Ref || cp.Ref == base {
			t.Errorf("copy %q has ref %q, taken", copied, cp.Ref)
		}
		if ok, err := c.Seen(ctx, s, cp.Ref); err != nil || !ok {
			t.Errorf("copy %q (ref %q) of %q: Seen = %v, %v; want true", copied, cp.Ref, base, ok, err)
		}
		if err := a.Drop(ctx, copied); err != nil {
			t.Fatalf("Drop(%q): %v", copied, err)
		}
		if ok, err := c.Seen(ctx, s, base); err != nil || !ok {
			t.Errorf("base %q after dropping its copy: Seen = %v, %v; want true", base, ok, err)
		}
	}

	if orphans := datastore.Orphans(e, base, mustList(ctx, t, a, nil, nil), nil); !slices.Equal(orphans, []string{fresh}) {
		t.Errorf("Orphans with no live worktree = %v, want [%s]", orphans, fresh)
	}
	if err := a.Drop(ctx, fresh); err != nil {
		t.Fatalf("Drop(%q): %v", fresh, err)
	}
	if err := a.Drop(ctx, fresh); err != nil {
		t.Errorf("Drop(%q) again: %v", fresh, err)
	}
	mustList(ctx, t, a, []string{base}, []string{fresh, copied})
	if ok, err := c.Seen(ctx, s, base); err != nil || !ok {
		t.Errorf("base %q at the end: Seen = %v, %v; want true", base, ok, err)
	}
}

func mustCreate(ctx context.Context, t *testing.T, a datastore.Admin, name, from string) datastore.Store {
	t.Helper()
	st, err := a.Create(ctx, name, from)
	if err != nil || !st.Created || st.Ref == "" {
		t.Fatalf("Create(%q, from %q) = %+v, %v", name, from, st, err)
	}
	return st
}

// mustList lists the stores and checks want are there and gone aren't.
func mustList(ctx context.Context, t *testing.T, a datastore.Admin, want, gone []string) []string {
	t.Helper()
	got, err := a.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Errorf("List = %v, missing %q", got, w)
		}
	}
	for _, g := range gone {
		if slices.Contains(got, g) {
			t.Errorf("List = %v, still has %q", got, g)
		}
	}
	return got
}

// start runs the image and returns the Server an Admin gets, waited on.
func start(ctx context.Context, t *testing.T, c Case) datastore.Server {
	t.Helper()
	dc, err := dockerapi.New(os.Getenv("DOCKER_HOST"))
	if err != nil {
		t.Fatalf("docker: %v", err)
	}
	t.Cleanup(func() { _ = dc.Close() })
	if err := dc.EnsureImage(ctx, c.Image); err != nil {
		t.Fatalf("pull %s: %v", c.Image, err)
	}
	ports := append([]int{c.Port}, c.Ports...)
	id, err := dc.ContainerCreate(ctx, engine.Spec{
		Name:  fmt.Sprintf("dx-datastoretest-%s-%d-%08x", c.Engine.Info().Name, time.Now().UnixNano(), rand.Uint32()),
		Image: c.Image, Env: c.Env, Cmd: c.Cmd, Ports: ports, Binds: files(t, c.Files),
		Labels: map[string]string{"io.displacer.test": "datastore"},
	})
	if err != nil {
		t.Fatalf("create %s: %v", c.Image, err)
	}
	t.Cleanup(func() { _ = dc.ContainerRemove(context.Background(), id) })
	if err := dc.ContainerStart(ctx, id); err != nil {
		t.Fatalf("start %s: %v", c.Image, err)
	}
	ci, err := dc.ContainerInspect(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	s := datastore.Server{
		Config: c.Engine.Defaults(envOf(c.Env), envOf(c.ClientEnv)),
		Port:   c.Port,
		Env:    envOf(c.Env),
		MaxAge: time.Minute,
		Note:   func(msg string) { t.Log(msg) },
		Exec: func(ctx context.Context, cmd []string, env ...string) (string, error) {
			res, err := dc.ContainerExec(ctx, id, cmd, env)
			if err != nil {
				return "", err
			}
			if res.ExitCode != 0 {
				return "", fmt.Errorf("%s exited %d: %s", cmd[0], res.ExitCode, strings.TrimSpace(res.Stderr+" "+res.Stdout))
			}
			return strings.TrimSpace(res.Stdout), nil
		},
		Dial: func(ctx context.Context, port int) (net.Conn, error) {
			hostPort := dockerapi.PublishedPort(ci, port)
			if hostPort == "" {
				return nil, fmt.Errorf("port %d isn't in the case's Port or Ports", port)
			}
			var d net.Dialer
			return d.DialContext(ctx, "tcp", "127.0.0.1:"+hostPort)
		},
	}
	ready := c.Ready
	if ready == 0 {
		ready = 2 * time.Minute
	}
	wctx, cancel := context.WithTimeout(ctx, ready)
	defer cancel()
	if err := c.Engine.Admin(s).Wait(wctx); err != nil {
		logs, _ := dc.ContainerLogs(ctx, id, 40)
		t.Fatalf("Wait: %v\n%s", err, logs)
	}
	return s
}

// files writes each file to a temporary directory and returns read-only
// binds that put it at its path in the container.
func files(t *testing.T, fs map[string]string) []string {
	t.Helper()
	var binds []string
	dir := t.TempDir()
	i := 0
	for path, content := range fs {
		i++
		host := filepath.Join(dir, fmt.Sprintf("%d-%s", i, filepath.Base(path)))
		if err := os.WriteFile(host, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		binds = append(binds, host+":"+path+":ro")
	}
	return binds
}

// envOf looks variables up in a KEY=value list.
func envOf(env []string) datastore.Env {
	return func(key string) string {
		for _, kv := range env {
			if k, v, ok := strings.Cut(kv, "="); ok && k == key {
				return v
			}
		}
		return ""
	}
}
