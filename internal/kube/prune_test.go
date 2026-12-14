package kube

import (
	"context"
	"io"
	"log"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/name"
	ggcr "github.com/google/go-containerregistry/pkg/registry"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"displacer.sh/displacer/internal/engine"
)

func deploymentOf(t *testing.T, cs *fake.Clientset, scope, name string) *appsv1.Deployment {
	t.Helper()
	d, err := cs.AppsV1().Deployments(nsName(scope)).Get(context.Background(), workloadName(name), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// push writes a random image to host/displacer/<repo>:dev and returns its digest.
func push(t *testing.T, host, repo string) v1.Hash {
	t.Helper()
	img, _ := random.Image(64, 1)
	ref, _ := name.ParseReference(host+"/displacer/"+repo+":dev", name.Insecure)
	if err := remote.Write(ref, img); err != nil {
		t.Fatal(err)
	}
	d, _ := img.Digest()
	return d
}

func TestEngine_PruneBuilds_KeepsWhatRunsDropsTheRest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := httptest.NewServer(ggcr.New(ggcr.Logger(log.New(io.Discard, "", 0))))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	e, cs := newTest()
	e.build = buildOptionsOf(Options{BuildKit: "tcp://x", PushRegistry: host, PullRegistry: "localhost:30500", InsecureRegistry: true})
	e.books.started = time.Now().Add(-2 * buildGrace)

	asleep := push(t, host, "o1/displacer-a-api")  // a workload runs it, asleep
	rebuilt := push(t, host, "o1/displacer-a-api") // rebuilt since, never run
	removed := push(t, host, "o1/displacer-b-api") // its instance is gone
	fresh := push(t, host, "o1/displacer-c-api")   // just built, workload coming
	e.noteBuilt(target{push: host, own: true}, "o1/displacer-c-api:dev")

	if _, err := e.Create(ctx, engine.Spec{Name: "dx_a.api", Image: "o1/displacer-a-api:dev", Built: true, Scope: "dx_a"}); err != nil {
		t.Fatal(err)
	}
	// Point the workload at the first build, as if it slept through the rebuild.
	d := deploymentOf(t, cs, "dx_a", "dx_a.api")
	d.Spec.Template.Spec.Containers[0].Image = "localhost:30500/displacer/o1/displacer-a-api@" + asleep.String()
	d.Spec.Replicas = new(int32)
	if _, err := cs.AppsV1().Deployments(d.Namespace).Update(ctx, d, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}

	if err := e.PruneBuilds(ctx, nil); err != nil {
		t.Fatal(err)
	}
	has := func(repo string, h v1.Hash) bool {
		ref, _ := name.ParseReference(host+"/displacer/"+repo+"@"+h.String(), name.Insecure)
		_, err := remote.Head(ref)
		return err == nil
	}
	if !has("o1/displacer-a-api", asleep) || !has("o1/displacer-c-api", fresh) {
		t.Error("pruned an image a workload runs or a fresh build")
	}
	if has("o1/displacer-a-api", rebuilt) || has("o1/displacer-b-api", removed) {
		t.Error("kept an image nothing runs")
	}
	keep, _ := name.ParseReference(host+"/displacer/o1/displacer-a-api:"+keepPrefix+shortDigest(asleep.String()), name.Insecure)
	if got, err := remote.Head(keep); err != nil || got.Digest != asleep {
		t.Errorf("keep tag = %v, %v", got, err)
	}

	tags, err := e.ImageTags(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(tags, " "), "o1/displacer-c-api:dev") || strings.Contains(strings.Join(tags, " "), keepPrefix) {
		t.Errorf("tags = %v", tags)
	}
	if err := e.ImageRemove(ctx, "o1/displacer-c-api:dev"); err != nil || has("o1/displacer-c-api", fresh) {
		t.Errorf("remove: %v", err)
	}
	if err := e.ImageRemove(ctx, "postgres:16"); err != nil {
		t.Errorf("remove of a pulled image: %v", err)
	}
}
