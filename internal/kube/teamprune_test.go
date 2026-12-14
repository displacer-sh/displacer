package kube

import (
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/name"
	ggcr "github.com/google/go-containerregistry/pkg/registry"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"displacer.sh/displacer/internal/engine"
)

// teamRegistry is a registry at <host>/acme; refuse makes it answer
// deletes with 405, as ECR's registry API does.
func teamRegistry(t *testing.T, refuse bool) string {
	t.Helper()
	reg := ggcr.New(ggcr.Logger(log.New(io.Discard, "", 0)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if refuse && r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		reg.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://") + "/acme"
}

func pushTo(t *testing.T, repo string) v1.Hash {
	t.Helper()
	img, _ := random.Image(64, 1)
	ref, _ := name.ParseReference(repo + ":dev")
	if err := remote.Write(ref, img); err != nil {
		t.Fatal(err)
	}
	d, _ := img.Digest()
	return d
}

func exists(repo string, d v1.Hash) bool {
	ref, _ := name.ParseReference(repo + "@" + d.String())
	_, err := remote.Head(ref)
	return err == nil
}

// replace pushes twice to repo (tag) and records the first as replaced,
// as ImageBuild does; it returns both digests.
func replace(t *testing.T, e *Engine, prefix, tag string) (old, cur v1.Hash) {
	t.Helper()
	tg, _ := e.build.targetOf(prefix, "")
	repo, _ := builtRepo(tag)
	old = pushTo(t, prefix+"/"+repo)
	cur = pushTo(t, prefix+"/"+repo)
	if err := e.noteReplaced(context.Background(), tg, prefix, tag, old.String()); err != nil {
		t.Fatal(err)
	}
	return old, cur
}

func age(e *Engine, by time.Duration) {
	e.replaced.mu.Lock()
	for i := range e.replaced.builds {
		e.replaced.builds[i].At = e.replaced.builds[i].At.Add(-by)
	}
	e.replaced.mu.Unlock()
}

func TestEngine_PruneBuilds_Team_DeletesReplacedKeepsWhatRuns(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	prefix := teamRegistry(t, false)
	e, cs := newTest()
	e.build = buildOptionsOf(Options{BuildKit: "tcp://x"})
	e.replaced.path = filepath.Join(t.TempDir(), "replaced.json")
	push := map[string]string{prefix: ""}

	asleepOld, _ := replace(t, e, prefix, "o1/displacer-a-api:dev") // a failed move left it running
	goneOld, goneCur := replace(t, e, prefix, "o1/displacer-b-api:dev")
	if _, err := e.Create(ctx, engine.Spec{Name: "dx_a.api", Image: "o1/displacer-a-api:dev", Built: true,
		Scope: "dx_a", BuildRegistry: prefix}); err != nil {
		t.Fatal(err)
	}
	d := deploymentOf(t, cs, "dx_a", "dx_a.api")
	d.Spec.Template.Spec.Containers[0].Image = prefix + "/displacer/o1/displacer-a-api@" + asleepOld.String()
	if _, err := cs.AppsV1().Deployments(d.Namespace).Update(ctx, d, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}

	// Within the grace nothing goes, but what runs is kept tagged at once.
	if err := e.PruneBuilds(ctx, push); err != nil {
		t.Fatal(err)
	}
	if !exists(prefix+"/displacer/o1/displacer-b-api", goneOld) {
		t.Fatal("deleted inside the grace")
	}
	keep, _ := name.ParseReference(prefix + "/displacer/o1/displacer-a-api:" + keepPrefix + shortDigest(asleepOld.String()))
	if _, err := remote.Head(keep); err != nil {
		t.Fatalf("not kept: %v", err)
	}

	// The record survives a restart.
	e2, _ := newTest()
	e2.build, e2.replaced.path = e.build, e.replaced.path
	e2.replaced.mu.Lock()
	e2.replaced.load()
	n := len(e2.replaced.builds)
	e2.replaced.mu.Unlock()
	if n != 2 {
		t.Fatalf("restart remembers %d builds", n)
	}

	age(e, teamGrace+time.Minute)
	if err := e.PruneBuilds(ctx, push); err != nil {
		t.Fatal(err)
	}
	if exists(prefix+"/displacer/o1/displacer-b-api", goneOld) {
		t.Error("a replaced build nothing runs is still there")
	}
	if !exists(prefix+"/displacer/o1/displacer-b-api", goneCur) || !exists(prefix+"/displacer/o1/displacer-a-api", asleepOld) {
		t.Error("deleted the current build or one a cluster runs")
	}
	// The one a workload runs stays booked, to go once nothing keeps it.
	if len(e.replaced.builds) != 1 || e.replaced.builds[0].Digest != asleepOld.String() {
		t.Errorf("record = %+v", e.replaced.builds)
	}
}

func TestEngine_PruneBuilds_RegistryRefusesDeletes_SaysOnceAndLetsGo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	prefix := teamRegistry(t, true)
	e, _ := newTest()
	e.build = buildOptionsOf(Options{BuildKit: "tcp://x"})
	replace(t, e, prefix, "o1/displacer-a-api:dev")
	replace(t, e, prefix, "o1/displacer-b-api:dev")
	age(e, teamGrace+time.Minute)

	err := e.PruneBuilds(ctx, map[string]string{prefix: ""})
	if err == nil || !strings.Contains(err.Error(), "expire untagged") || strings.Count(err.Error(), "expire untagged") != 1 {
		t.Fatalf("err = %v", err)
	}
	if len(e.replaced.builds) != 0 {
		t.Errorf("still waiting on a registry that won't delete: %+v", e.replaced.builds)
	}
	replace(t, e, prefix, "o1/displacer-c-api:dev")
	age(e, teamGrace+time.Minute)
	if err := e.PruneBuilds(ctx, map[string]string{prefix: ""}); err != nil {
		t.Errorf("said it again: %v", err)
	}
}

func TestEngine_GHCRDelete_UsesPackageVersions(t *testing.T) {
	t.Parallel()
	var calls []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.EscapedPath())
		if r.Header.Get("Authorization") != "Bearer pat" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case strings.HasPrefix(r.URL.Path, "/orgs/"):
			w.WriteHeader(http.StatusNotFound) // kk is a user
		case r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `[{"id": 7, "name": "sha256:aa"}, {"id": 9, "name": "sha256:bb"}]`)
		case r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/versions/9"):
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer api.Close()
	e, _ := newTest()
	e.githubAPI = api.URL
	tg := target{push: "ghcr.io/kk", pull: "ghcr.io/kk", auth: header(t, dockerAuth{Username: "kk", Password: "pat"})}
	if err := e.deleteBuild(context.Background(), tg, "ghcr.io/kk/displacer/o1/x", "sha256:bb"); err != nil {
		t.Fatal(err)
	}
	want := "DELETE /users/kk/packages/container/displacer%2Fo1%2Fx/versions/9"
	if calls[len(calls)-1] != want {
		t.Errorf("calls = %v", calls)
	}
}
