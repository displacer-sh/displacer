package node

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	ggcr "github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"

	"displacer.sh/displacer/internal/registry"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// privateRegistry serves an in-memory registry that wants bot:pw, with
// one image, <host>/acme/api:1, and returns the host.
func privateRegistry(t *testing.T) string {
	t.Helper()
	reg := ggcr.New(ggcr.Logger(log.New(io.Discard, "", 0)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if u, p, ok := req.BasicAuth(); !ok || u != "bot" || p != "pw" {
			w.Header().Set("WWW-Authenticate", `Basic realm="test"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		reg.ServeHTTP(w, req)
	}))
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(srv.URL, "http://")
	img, err := random.Image(64, 1)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := name.ParseReference(host + "/acme/api:1")
	if err != nil {
		t.Fatal(err)
	}
	if err := remote.Write(ref, img, remote.WithAuth(&authn.Basic{Username: "bot", Password: "pw"})); err != nil {
		t.Fatal(err)
	}
	return host
}

// as is ctx with owner as the person asking.
func as(ctx context.Context, owner string) context.Context {
	return withCaller(ctx, caller{peer: &tunnel.Peer{Name: owner, Fingerprint: "fp-" + owner}, owner: owner})
}

// teamRuntime is an agent whose team has one registry environment for
// <host>/acme, which only alice may use.
func teamRuntime(t *testing.T, host string) (*fakeDocker, *Runtime) {
	t.Helper()
	f, c := newFakeDocker(t)
	team := registry.TeamLogin{Env: "registry.acme", Prefix: host + "/acme", Login: registry.Login{
		Source: "environment registry.acme", Scope: "env:registry.acme",
		Auth: authn.AuthConfig{Username: "bot", Password: "pw"}}}
	rt := New(c, "devbox", nil, Options{Owned: true,
		PrivateImages: filepath.Join(t.TempDir(), "private.json"),
		TeamLogins:    func(context.Context) ([]registry.TeamLogin, error) { return []registry.TeamLogin{team}, nil },
		Authorize: func(_ context.Context, _ *tunnel.Peer, op Op) error {
			if op.Env == "registry.acme" && op.Owner != "alice" {
				return errors.New("not granted")
			}
			return nil
		}})
	return f, rt
}

func TestEnsureImage_TeamLogin_PullsWithItAndMarksPrivate(t *testing.T) {
	host := privateRegistry(t)
	f, rt := teamRuntime(t, host)
	ref := host + "/acme/api:1"
	if err := rt.EnsureImage(as(context.Background(), "alice"), ref); err != nil {
		t.Fatal(err)
	}
	if len(f.pulls) != 1 {
		t.Fatalf("pulls = %+v", f.pulls)
	}
	raw, _ := base64.URLEncoding.DecodeString(f.pulls[0].Auth)
	if !strings.Contains(string(raw), `"username":"bot"`) {
		t.Fatalf("pulled with auth %s", raw)
	}
	if !rt.isPrivate(ref) {
		t.Fatal("an image pulled with a login isn't private")
	}
}

func TestEnsureImage_PrivateImagePresent_RefusedWithoutAccess(t *testing.T) {
	host := privateRegistry(t)
	f, rt := teamRuntime(t, host)
	ref := host + "/acme/api:1"
	ctx := context.Background()
	if err := rt.EnsureImage(as(ctx, "alice"), ref); err != nil {
		t.Fatal(err)
	}
	err := rt.EnsureImage(as(ctx, "bob"), ref)
	if !errors.Is(err, registry.ErrDenied) {
		t.Fatalf("bob used alice's private image: err = %v", err)
	}
	if strings.Contains(err.Error(), "pw") {
		t.Fatalf("error carries the password: %v", err)
	}
	if _, err := rt.WarmImageFor(as(ctx, "bob"), "bob", ref); !errors.Is(err, registry.ErrDenied) {
		t.Fatalf("warming told bob the image is here: err = %v", err)
	}
	if err := rt.EnsureImage(as(ctx, "alice"), ref); err != nil {
		t.Fatalf("alice refused her own image: %v", err)
	}
	if len(f.pulls) != 1 {
		t.Fatalf("pulled again: %+v", f.pulls)
	}
}

func TestEnsureImage_PrivateList_SurvivesRestart(t *testing.T) {
	host := privateRegistry(t)
	_, rt := teamRuntime(t, host)
	ref := host + "/acme/api:1"
	if err := rt.EnsureImage(as(context.Background(), "alice"), ref); err != nil {
		t.Fatal(err)
	}
	again := New(rt.Engine, "devbox", nil, Options{Owned: true, PrivateImages: rt.opts.PrivateImages})
	if !again.isPrivate(ref) {
		t.Fatal("the private list was lost")
	}
}

func TestEnsureImage_AnonymousPull_NotPrivate(t *testing.T) {
	f, c := newFakeDocker(t)
	rt := New(c, "devbox", nil, Options{Owned: true})
	if err := rt.EnsureImage(as(context.Background(), "bob"), "postgres:17"); err != nil {
		t.Fatal(err)
	}
	if len(f.pulls) != 1 || f.pulls[0].Auth != "" || rt.isPrivate("postgres:17") {
		t.Fatalf("pulls = %+v, private = %v", f.pulls, rt.isPrivate("postgres:17"))
	}
}

func TestEnsureImage_Laptop_UsesOwnLoginAndSharesNothing(t *testing.T) {
	f, c := newFakeDocker(t)
	login := registry.Login{Source: "docker config", Scope: "config", Auth: authn.AuthConfig{Username: "me", Password: "pat"}}
	rt := New(c, "laptop", nil, Options{Registry: func(string) (registry.Login, error) { return login, nil }})
	if err := rt.EnsureImage(context.Background(), "ghcr.io/me/app:1"); err != nil {
		t.Fatal(err)
	}
	if len(f.pulls) != 1 || f.pulls[0].Auth != login.Header() {
		t.Fatalf("pulls = %+v", f.pulls)
	}
	if rt.isPrivate("ghcr.io/me/app:1") {
		t.Fatal("a laptop marked an image private")
	}
}

func TestBuildTarget_PushLogin_OnlyForThoseGranted(t *testing.T) {
	ctx := context.Background()
	team := registry.TeamLogin{Env: "registry.acme", Prefix: "ghcr.io/acme", Push: true,
		Login: registry.Login{Auth: authn.AuthConfig{Username: "bot", Password: "pw"}}}
	pullOnly := registry.TeamLogin{Env: "registry.aaa", Prefix: "ghcr.io/other",
		Login: registry.Login{Auth: authn.AuthConfig{Username: "x", Password: "y"}}}
	_, c := newFakeDocker(t)
	rt := New(c, "devbox", nil, Options{Owned: true,
		TeamLogins: func(context.Context) ([]registry.TeamLogin, error) {
			return []registry.TeamLogin{pullOnly, team}, nil
		},
		Authorize: func(_ context.Context, _ *tunnel.Peer, op Op) error {
			if op.Env == "registry.acme" && op.Owner != "alice" {
				return errors.New("not granted")
			}
			return nil
		}})
	if prefix, l := rt.buildTarget(as(ctx, "alice")); prefix != "ghcr.io/acme" || l.Anonymous() {
		t.Errorf("alice: %q %+v", prefix, l)
	}
	if prefix, _ := rt.buildTarget(as(ctx, "bob")); prefix != "" {
		t.Errorf("bob pushes to %q", prefix)
	}

	// Nobody runs a build from there by naming it in a compose file.
	if err := rt.checkNotBuilt(ctx, "ghcr.io/acme/displacer/abc/displacer-x-api@sha256:00"); !errors.Is(err, registry.ErrDenied) {
		t.Errorf("err = %v", err)
	}
	if err := rt.checkNotBuilt(ctx, "ghcr.io/acme/api:1"); err != nil {
		t.Errorf("an ordinary image refused: %v", err)
	}
}

func TestForgetBuilds_Docker_RemovesOnlyTheOwnersGoneBuilds(t *testing.T) {
	f, c := newFakeDocker(t)
	rt := New(c, "devbox", nil, Options{Owned: true})
	for _, img := range []string{"o1/displacer-demo-gone-api:dev", "o1/displacer-demo-api:dev",
		"o2/displacer-demo-gone-api:dev", "o1/displacer-demo-x-api:dev", "postgres:16"} {
		f.images[img] = true
	}
	p := wire.ForgetBuilds{Prefix: "displacer-demo-", Services: []string{"api"},
		Live: []string{"displacer-demo-api:dev"}, Others: []string{"displacer-demo-x-"}}
	out, err := rt.ForgetBuilds(context.Background(), "o1", p)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Removed) != 1 || out.Removed[0] != "o1/displacer-demo-gone-api:dev" {
		t.Errorf("removed = %v", out.Removed)
	}
	if f.images["o1/displacer-demo-gone-api:dev"] || !f.images["o2/displacer-demo-gone-api:dev"] || !f.images["o1/displacer-demo-api:dev"] {
		t.Errorf("images = %v", f.images)
	}
}

func TestTeamAuth_ECRLogin_AsksAWSOnlyForItsImages(t *testing.T) {
	const ecrHost = "123456789012.dkr.ecr.eu-west-2.amazonaws.com"
	f, c := newFakeDocker(t)
	ecrLogin, err := registry.FromEnv("registry.ecr", map[string]string{"REGISTRY": ecrHost, "AUTH": "aws"})
	if err != nil {
		t.Fatal(err)
	}
	rt := New(c, "devbox", nil, Options{
		TeamLogins: func(context.Context) ([]registry.TeamLogin, error) { return []registry.TeamLogin{ecrLogin}, nil },
	})
	var asked []string
	rt.ecr = registry.NewECRWith(func(_ context.Context, region string) (string, string, time.Time, error) {
		asked = append(asked, region)
		return "AWS", "ecr-pw", time.Now().Add(12 * time.Hour), nil
	})
	ctx := context.Background()
	if err := rt.EnsureImage(ctx, "ghcr.io/acme/api:1"); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 0 {
		t.Fatalf("a GHCR pull asked AWS: %v", asked)
	}
	if err := rt.EnsureImage(ctx, ecrHost+"/api:1"); err != nil {
		t.Fatal(err)
	}
	raw, _ := base64.URLEncoding.DecodeString(f.pulls[len(f.pulls)-1].Auth)
	if len(asked) != 1 || asked[0] != "eu-west-2" || !strings.Contains(string(raw), `"password":"ecr-pw"`) {
		t.Fatalf("asked %v, pulled with %s", asked, raw)
	}

	rt.ecr = registry.NewECRWith(func(context.Context, string) (string, string, time.Time, error) {
		return "", "", time.Time{}, registry.NoAWSCredentials{Cause: errors.New("no EC2 IMDS role found")}
	})
	got := rt.teamAuth(ctx, ecrLogin)
	if !got.Login.Anonymous() || !strings.Contains(got.Login.Source, "which got no ECR password: this machine has no AWS") ||
		strings.Contains(got.Login.Source, "IMDS") {
		t.Fatalf("failed login = %+v", got.Login)
	}
}
