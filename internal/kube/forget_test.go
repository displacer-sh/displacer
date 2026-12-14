package kube

import (
	"context"
	"io"
	"log"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/name"
	ggcr "github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"displacer.sh/displacer/internal/engine"
)

func TestEngine_ForgetBuilds_GoneInstances_OwnAndTeam(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := httptest.NewServer(ggcr.New(ggcr.Logger(log.New(io.Discard, "", 0))))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	prefix := teamRegistry(t, false)
	e, cs := newTest()
	e.build = buildOptionsOf(Options{BuildKit: "tcp://x", PushRegistry: host, PullRegistry: host, InsecureRegistry: true})
	e.books.started = time.Now().Add(-2 * buildGrace)
	e.replaced.path = filepath.Join(t.TempDir(), "replaced.json")

	gone := push(t, host, "o1/displacer-demo-gone-api")
	live := push(t, host, "o1/displacer-demo-api")
	running := push(t, host, "o1/displacer-demo-asleep-api") // gone, but a workload still runs it
	if _, err := e.Create(ctx, engine.Spec{Name: "dx_demo.api", Image: "o1/displacer-demo-asleep-api:dev", Built: true, Scope: "dx_demo"}); err != nil {
		t.Fatal(err)
	}
	d := deploymentOf(t, cs, "dx_demo", "dx_demo.api")
	d.Spec.Template.Spec.Containers[0].Image = host + "/displacer/o1/displacer-demo-asleep-api@" + running.String()
	if _, err := cs.AppsV1().Deployments(d.Namespace).Update(ctx, d, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	teamOld, teamCur := replace(t, e, prefix, "o1/displacer-demo-gone-web:dev")
	_, teamLive := replace(t, e, prefix, "o1/displacer-demo-web:dev")

	match := func(tag string) bool {
		return strings.Contains(tag, "-gone-") || strings.Contains(tag, "-asleep-")
	}
	removed, err := e.ForgetBuilds(ctx, match, map[string]string{prefix: ""})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(removed)
	if want := []string{"o1/displacer-demo-gone-api:dev", "o1/displacer-demo-gone-web:dev"}; !slices.Equal(removed, want) {
		t.Errorf("removed = %v, want %v", removed, want)
	}
	has := func(repo string, h interface{ String() string }) bool {
		ref, _ := name.ParseReference(repo+"@"+h.String(), name.Insecure)
		_, err := remote.Head(ref)
		return err == nil
	}
	if has(host+"/displacer/o1/displacer-demo-gone-api", gone) {
		t.Error("the gone instance's build is still in the cluster's registry")
	}
	if !has(host+"/displacer/o1/displacer-demo-api", live) || !has(host+"/displacer/o1/displacer-demo-asleep-api", running) {
		t.Error("deleted a live build or one a workload runs")
	}
	if has(prefix+"/displacer/o1/displacer-demo-gone-web", teamCur) || has(prefix+"/displacer/o1/displacer-demo-gone-web", teamOld) {
		t.Error("the gone instance's team builds are still there")
	}
	if !has(prefix+"/displacer/o1/displacer-demo-web", teamLive) {
		t.Error("deleted a live team build")
	}
	for _, p := range e.replaced.pushed {
		if strings.Contains(p.Repo, "-gone-") {
			t.Errorf("record still holds %s", p.Repo)
		}
	}
}
