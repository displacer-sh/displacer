package redis

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"displacer.sh/displacer/internal/datastore"
	"displacer.sh/displacer/internal/dockerapi"
	"displacer.sh/displacer/internal/engine"
)

// server starts image and returns a Server on it, for tests the suite
// doesn't cover.
func server(ctx context.Context, t *testing.T, image string) datastore.Server {
	t.Helper()
	if os.Getenv("DISPLACER_DATASTORE_TEST") == "" {
		t.Skip("DISPLACER_DATASTORE_TEST is unset")
	}
	dc, err := dockerapi.New(os.Getenv("DOCKER_HOST"))
	if err != nil {
		t.Fatalf("docker: %v", err)
	}
	t.Cleanup(func() { _ = dc.Close() })
	if err := dc.EnsureImage(ctx, image); err != nil {
		t.Fatalf("pull %s: %v", image, err)
	}
	id, err := dc.ContainerCreate(ctx, engine.Spec{
		Name:  fmt.Sprintf("dx-datastoretest-redis-pending-%d", time.Now().UnixNano()),
		Image: image, Labels: map[string]string{"io.displacer.test": "datastore"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { _ = dc.ContainerRemove(context.Background(), id) })
	if err := dc.ContainerStart(ctx, id); err != nil {
		t.Fatalf("start: %v", err)
	}
	return datastore.Server{
		Config: datastore.Config{Name: "0"}, Port: port,
		Env: func(string) string { return "" },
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
	}
}

func TestAdmin_Create_RedoesInterruptedCopy(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s := server(ctx, t, "valkey/valkey:9.0")
	e := Valkey()
	a := e.Admin(s)
	if err := a.Wait(ctx); err != nil {
		t.Fatalf("Wait: %v", err)
	}
	cli := func(db string, args ...string) string {
		t.Helper()
		out, err := s.Exec(ctx, append([]string{"valkey-cli", "-e", "-n", db}, args...))
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return out
	}
	name := e.OverlayName("0", "feat-x")
	cli("0", "SET", "base-key", "1")
	// A copy into 5 that stopped halfway: pending marker, a stray key, and
	// no base-key yet. And a pending copy of another store, for Drop.
	cli("5", "SET", Marker, Pending+name)
	cli("5", "SET", "stray", "1")
	other := e.OverlayName("0", "other")
	cli("6", "SET", Marker, Pending+other)

	if got, err := a.List(ctx); err != nil || !slices.Contains(got, name) || !slices.Contains(got, other) {
		t.Errorf("List = %v, %v; want the half-made stores by name, for prune", got, err)
	}
	if e.Owns("0", Pending+name) {
		t.Errorf("Owns claims a pending marker")
	}

	st, err := a.Create(ctx, name, "0")
	if err != nil || st.Ref != "5" || !st.Created {
		t.Fatalf("Create = %+v, %v; want ref 5, created", st, err)
	}
	if got := cli("5", "GET", Marker); got != name {
		t.Errorf("marker = %q, want %q", got, name)
	}
	if cli("5", "EXISTS", "base-key") != "1" || cli("5", "EXISTS", "stray") != "0" {
		t.Errorf("database 5 isn't a clean copy: %s", cli("5", "KEYS", "*"))
	}
	if got, err := a.List(ctx); err != nil || !slices.Contains(got, name) {
		t.Errorf("List = %v, %v; want %q", got, err, name)
	}

	if err := a.Drop(ctx, other); err != nil {
		t.Fatalf("Drop(pending %q): %v", other, err)
	}
	if got := cli("6", "DBSIZE"); got != "0" {
		t.Errorf("pending database after Drop has %s keys", got)
	}
}
