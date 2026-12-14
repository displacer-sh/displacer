package kube

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"displacer.sh/displacer/internal/engine"
)

func header(t *testing.T, a dockerAuth) string {
	t.Helper()
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	return base64.URLEncoding.EncodeToString(b)
}

func TestDockerConfigJSON_Logins_KubeletForm(t *testing.T) {
	t.Parallel()
	basic := base64.StdEncoding.EncodeToString([]byte("bot:s3cret"))
	tests := []struct {
		name, image string
		auth        dockerAuth
		key         string
		wantErr     bool
	}{
		{"ghcr", "ghcr.io/acme/api:1", dockerAuth{Username: "bot", Password: "s3cret"}, "ghcr.io", false},
		{"docker hub", "acme/api", dockerAuth{Username: "bot", Password: "s3cret"}, "https://index.docker.io/v1/", false},
		{"auth only", "reg.example:5000/x", dockerAuth{Auth: basic}, "reg.example:5000", false},
		{"identity token", "ghcr.io/acme/api", dockerAuth{IdentityToken: "t"}, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, _, err := dockerConfigJSON(tt.image, header(t, tt.auth))
			if tt.wantErr {
				if err == nil {
					t.Fatal("token accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var cfg struct {
				Auths map[string]struct{ Auth string } `json:"auths"`
			}
			if err := json.Unmarshal(b, &cfg); err != nil {
				t.Fatal(err)
			}
			if cfg.Auths[tt.key].Auth != basic {
				t.Errorf("auths = %s", b)
			}
		})
	}
}

func TestEngine_Create_PullAuth_SecretAndAlways(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e, cs := newTest()
	h := header(t, dockerAuth{Username: "bot", Password: "one"})
	spec := engine.Spec{Name: "dx_demo.api", Image: "ghcr.io/acme/api:1", Scope: "dx_demo", PullAuth: h}
	if _, err := e.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	ns := nsName("dx_demo")
	d, _ := cs.AppsV1().Deployments(ns).Get(ctx, workloadName(spec.Name), metav1.GetOptions{})
	pod := d.Spec.Template.Spec
	if len(pod.ImagePullSecrets) != 1 || pod.Containers[0].ImagePullPolicy != corev1.PullAlways {
		t.Fatalf("pod = %+v %s", pod.ImagePullSecrets, pod.Containers[0].ImagePullPolicy)
	}
	sec, err := cs.CoreV1().Secrets(ns).Get(ctx, pod.ImagePullSecrets[0].Name, metav1.GetOptions{})
	if err != nil || sec.Type != corev1.SecretTypeDockerConfigJson {
		t.Fatalf("secret = %+v, %v", sec, err)
	}

	// A rotated login updates the secret.
	if err := e.Remove(ctx, spec.Name); err != nil {
		t.Fatal(err)
	}
	spec.PullAuth = header(t, dockerAuth{Username: "bot", Password: "two"})
	if _, err := e.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	sec, _ = cs.CoreV1().Secrets(ns).Get(ctx, sec.Name, metav1.GetOptions{})
	two := base64.StdEncoding.EncodeToString([]byte("bot:two"))
	if !strings.Contains(string(sec.Data[corev1.DockerConfigJsonKey]), two) {
		t.Errorf("secret not updated: %s", sec.Data[corev1.DockerConfigJsonKey])
	}

	// Anonymous: no secret, still Always.
	if _, err := e.Create(ctx, engine.Spec{Name: "dx_demo.web", Image: "nginx", Scope: "dx_demo"}); err != nil {
		t.Fatal(err)
	}
	d, _ = cs.AppsV1().Deployments(ns).Get(ctx, workloadName("dx_demo.web"), metav1.GetOptions{})
	if len(d.Spec.Template.Spec.ImagePullSecrets) != 0 || d.Spec.Template.Spec.Containers[0].ImagePullPolicy != corev1.PullAlways {
		t.Errorf("anonymous pod = %+v", d.Spec.Template.Spec)
	}
}

func TestEngine_Create_BuildRegistryImage_Refused(t *testing.T) {
	t.Parallel()
	e, _ := newTest()
	e.build = buildOptionsOf(Options{BuildKit: "tcp://x", PushRegistry: "reg.svc:5000", PullRegistry: "localhost:30500"})
	for _, img := range []string{"localhost:30500/displacer/other/x@sha256:00", "reg.svc:5000/displacer/other/x:dev"} {
		_, err := e.Create(context.Background(), engine.Spec{Name: "a", Image: img, Scope: "s"})
		if err == nil || !strings.Contains(err.Error(), "build registry") {
			t.Errorf("%s: err = %v", img, err)
		}
	}
}
