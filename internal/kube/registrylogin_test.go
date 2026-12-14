package kube

import (
	"context"
	"encoding/base64"
	"io"
	"log"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	ggcr "github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"golang.org/x/crypto/bcrypt"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"displacer.sh/displacer/internal/engine"
)

func TestEngine_EnsureRegistryLogin_WritesHtpasswdAndUsesIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e, cs := newTest()
	e.build = buildOptions{push: "reg:5000", pull: "localhost:30500"}
	reg := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "displacer-registry", Namespace: "displacer-system"}}
	if _, err := cs.AppsV1().Deployments("displacer-system").Create(ctx, reg, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "registry-login")
	if err := e.EnsureRegistryLogin(ctx, "displacer-registry", file); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(file)
	pass := strings.TrimSpace(string(b))
	if len(pass) < 32 {
		t.Fatalf("password %q is too short", pass)
	}
	s, err := cs.CoreV1().Secrets("displacer-system").Get(ctx, "displacer-registry-login", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	user, hash, _ := strings.Cut(strings.TrimSpace(string(s.Data["htpasswd"])), ":")
	if user != registryUser || bcrypt.CompareHashAndPassword([]byte(hash), []byte(pass)) != nil {
		t.Errorf("htpasswd %q doesn't hold the kept password", s.Data["htpasswd"])
	}
	d, _ := cs.AppsV1().Deployments("displacer-system").Get(ctx, "displacer-registry", metav1.GetOptions{})
	first := d.Spec.Template.Annotations[annLogin]
	if first == "" {
		t.Error("the registry's pod template doesn't name its login")
	}
	tg, _ := e.build.targetOf("", "")
	if u, p, err := userPass(tg.auth); err != nil || u != registryUser || p != pass || !tg.own {
		t.Errorf("own target login = %q, %q, %v (own %v)", u, p, err, tg.own)
	}

	// A restart keeps the password, so the registry isn't restarted.
	if err := e.EnsureRegistryLogin(ctx, "displacer-registry", file); err != nil {
		t.Fatal(err)
	}
	d, _ = cs.AppsV1().Deployments("displacer-system").Get(ctx, "displacer-registry", metav1.GetOptions{})
	if got := d.Spec.Template.Annotations[annLogin]; got != first {
		t.Errorf("login annotation changed from %s to %s with the same password", first, got)
	}
}

func TestEngine_EnsureRegistryLogin_NoRegistry_LeavesItOpen(t *testing.T) {
	t.Parallel()
	e, cs := newTest()
	if err := e.EnsureRegistryLogin(context.Background(), "", filepath.Join(t.TempDir(), "x")); err != nil {
		t.Fatal(err)
	}
	if e.build.auth() != "" {
		t.Error("a login was set with no registry named")
	}
	if l, _ := cs.CoreV1().Secrets("displacer-system").List(context.Background(), metav1.ListOptions{}); len(l.Items) != 0 {
		t.Error("a secret was written with no registry named")
	}
}

func TestEngine_Create_BuiltWithRegistryLogin_GetsPullSecret(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := httptest.NewServer(ggcr.New(ggcr.Logger(log.New(io.Discard, "", 0))))
	defer srv.Close()
	e, cs := newTest()
	e.build = buildOptionsOf(Options{BuildKit: "tcp://127.0.0.1:1234", PushRegistry: strings.TrimPrefix(srv.URL, "http://"),
		PullRegistry: "localhost:30500", InsecureRegistry: true})
	e.build.setAuth(registryAuth(registryUser, "s3cret"))
	tag := "abc123/displacer-demo-api:dev"
	img, _ := random.Image(64, 1)
	own, _ := e.build.targetOf("", "")
	ref, _ := name.ParseReference(own.pushRef(tag), name.Insecure)
	if err := remote.Write(ref, img); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Create(ctx, engine.Spec{Name: "dx_demo.api", Image: tag, Built: true, Scope: "dx_demo"}); err != nil {
		t.Fatal(err)
	}
	dep, _ := cs.AppsV1().Deployments(nsName("dx_demo")).Get(ctx, workloadName("dx_demo.api"), metav1.GetOptions{})
	ps := dep.Spec.Template.Spec.ImagePullSecrets
	if len(ps) != 1 {
		t.Fatalf("pull secrets = %v, want the build registry's", ps)
	}
	s, err := cs.CoreV1().Secrets(nsName("dx_demo")).Get(ctx, ps[0].Name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	want := base64.StdEncoding.EncodeToString([]byte(registryUser + ":s3cret"))
	if cfg := string(s.Data[corev1.DockerConfigJsonKey]); !strings.Contains(cfg, `"localhost:30500"`) || !strings.Contains(cfg, want) {
		t.Errorf("pull secret = %s, want the login for localhost:30500", cfg)
	}
}
