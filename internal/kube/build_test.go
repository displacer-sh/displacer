package kube

import (
	"context"
	"io"
	"log"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	ggcr "github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"displacer.sh/displacer/internal/engine"
)

func TestBuiltRepo_Tags_UnderDisplacer(t *testing.T) {
	t.Parallel()
	tests := []struct{ tag, repo, ref string }{
		{"abc123/displacer-x-api:dev", "displacer/abc123/displacer-x-api", "dev"},
		{"displacer-x-api:dev", "displacer/displacer-x-api", "dev"},
		{"localhost:5000/x", "displacer/localhost:5000/x", "dev"},
	}
	for _, tt := range tests {
		repo, ref := builtRepo(tt.tag)
		if repo != tt.repo || ref != tt.ref {
			t.Errorf("%s -> %s %s", tt.tag, repo, ref)
		}
	}
}

func TestEngine_Create_Built_RunsPushedDigest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := httptest.NewServer(ggcr.New(ggcr.Logger(log.New(io.Discard, "", 0))))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")

	e, cs := newTest()
	e.build = buildOptionsOf(Options{BuildKit: "tcp://127.0.0.1:1234", PushRegistry: host,
		PullRegistry: "localhost:30500", InsecureRegistry: true})
	if c := e.Caps(); !c.Build || !c.LocalImages {
		t.Errorf("caps = %+v", c)
	}

	tag := "abc123/displacer-demo-api:dev"
	img, _ := random.Image(64, 1)
	own, _ := e.build.targetOf("", "")
	ref, _ := name.ParseReference(own.pushRef(tag), name.Insecure)
	if err := remote.Write(ref, img); err != nil {
		t.Fatal(err)
	}
	d, _ := img.Digest()

	if _, err := e.Create(ctx, engine.Spec{Name: "dx_demo.api", Image: tag, Built: true, Scope: "dx_demo"}); err != nil {
		t.Fatal(err)
	}
	dep, _ := cs.AppsV1().Deployments(nsName("dx_demo")).Get(ctx, workloadName("dx_demo.api"), metav1.GetOptions{})
	want := "localhost:30500/displacer/abc123/displacer-demo-api@" + d.String()
	if got := dep.Spec.Template.Spec.Containers[0].Image; got != want {
		t.Errorf("image = %s, want %s", got, want)
	}

	// Not built yet: refused with a reason.
	_, err := e.Create(ctx, engine.Spec{Name: "dx_demo.web", Image: "abc123/displacer-demo-web:dev", Built: true, Scope: "dx_demo"})
	if err == nil || !strings.Contains(err.Error(), "isn't in the registry") {
		t.Errorf("err = %v", err)
	}
}

func TestEngine_NoBuildKit_NoBuilds(t *testing.T) {
	t.Parallel()
	e, _ := newTest()
	if e.Caps().Build {
		t.Error("builds on without BuildKit")
	}
	if err := e.ImageBuild(context.Background(), strings.NewReader(""), engine.Build{Tag: "x:dev"}); err == nil {
		t.Error("build accepted")
	}
}

func TestEngine_Create_TeamRegistry_RunsItsDigestWithSecret(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := httptest.NewServer(ggcr.New(ggcr.Logger(log.New(io.Discard, "", 0))))
	defer srv.Close()
	prefix := strings.TrimPrefix(srv.URL, "http://") + "/acme"

	e, cs := newTest()
	e.build = buildOptionsOf(Options{BuildKit: "tcp://127.0.0.1:1234"}) // no registry of its own
	tag := "abc123/displacer-demo-api:dev"
	img, _ := random.Image(64, 1)
	ref, _ := name.ParseReference(prefix + "/displacer/abc123/displacer-demo-api:dev")
	if err := remote.Write(ref, img); err != nil {
		t.Fatal(err)
	}
	d, _ := img.Digest()

	auth := header(t, dockerAuth{Username: "bot", Password: "pw"})
	spec := engine.Spec{Name: "dx_demo.api", Image: tag, Built: true, Scope: "dx_demo", BuildRegistry: prefix, PullAuth: auth}
	if _, err := e.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	pod := deploymentOf(t, cs, "dx_demo", "dx_demo.api").Spec.Template.Spec
	if want := prefix + "/displacer/abc123/displacer-demo-api@" + d.String(); pod.Containers[0].Image != want {
		t.Errorf("image = %s, want %s", pod.Containers[0].Image, want)
	}
	if len(pod.ImagePullSecrets) != 1 {
		t.Errorf("pull secrets = %v", pod.ImagePullSecrets)
	}

	// Without a team registry there's nowhere to have built it.
	spec.BuildRegistry, spec.Name = "", "dx_demo.web"
	if _, err := e.Create(ctx, spec); err == nil || !strings.Contains(err.Error(), "--push") {
		t.Errorf("err = %v", err)
	}
}
