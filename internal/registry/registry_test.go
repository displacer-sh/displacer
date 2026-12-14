package registry

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/authn"
)

func TestCovers_Prefixes_MatchWholePathParts(t *testing.T) {
	t.Parallel()
	tests := []struct {
		prefix, ref string
		want        bool
	}{
		{"ghcr.io/acme", "ghcr.io/acme/api:1", true},
		{"ghcr.io/acme/", "ghcr.io/acme/api", true},
		{"ghcr.io/acme", "ghcr.io/acmeco/api", false},
		{"ghcr.io", "ghcr.io/acme/api", true},
		{"docker.io", "postgres:16", true},
		{"acme", "acme/api", true},
		{"acme", "postgres", false},
		{"123.dkr.ecr.us-east-1.amazonaws.com/team", "123.dkr.ecr.us-east-1.amazonaws.com/team/api@sha256:" + sha, true},
		{"localhost:5000", "localhost:5000/x", true},
		{"", "postgres", false},
		{"ghcr.io/acme", "NOT A REF", false},
	}
	for _, tt := range tests {
		if got := Covers(tt.prefix, tt.ref); got != tt.want {
			t.Errorf("Covers(%q, %q) = %v, want %v", tt.prefix, tt.ref, got, tt.want)
		}
	}
}

const sha = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestMatching_SeveralPrefixes_LongestFirst(t *testing.T) {
	t.Parallel()
	logins := []TeamLogin{
		{Env: "registry.b", Prefix: "ghcr.io"},
		{Env: "registry.a", Prefix: "ghcr.io/acme"},
		{Env: "registry.c", Prefix: "quay.io"},
	}
	got := Matching(logins, "ghcr.io/acme/api")
	if len(got) != 2 || got[0].Env != "registry.a" || got[1].Env != "registry.b" {
		t.Fatalf("Matching = %+v", got)
	}
}

func TestFromEnv_Values_CheckedWithoutLeaking(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, env string
		values    map[string]string
		wantErr   bool
	}{
		{"ok", "registry.acme", map[string]string{"REGISTRY": "ghcr.io/acme/", "USERNAME": "bot", "PASSWORD": "s3cret"}, false},
		{"not registry", "prod", map[string]string{"REGISTRY": "ghcr.io", "USERNAME": "bot", "PASSWORD": "s3cret"}, true},
		{"no registry", "registry.acme", map[string]string{"USERNAME": "bot", "PASSWORD": "s3cret"}, true},
		{"no password", "registry.acme", map[string]string{"REGISTRY": "ghcr.io", "USERNAME": "s3cret"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l, err := FromEnv(tt.env, tt.values)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v", err)
			}
			if err != nil {
				if strings.Contains(err.Error(), "s3cret") {
					t.Fatalf("error leaks a value: %v", err)
				}
				return
			}
			if l.Prefix != "ghcr.io/acme" || l.Login.Auth.Password != "s3cret" || l.Login.Scope != "env:registry.acme" {
				t.Fatalf("login = %+v", l)
			}
		})
	}
}

func TestHeader_Login_IsDockerAuthConfig(t *testing.T) {
	t.Parallel()
	l := Login{Source: "x", Auth: authn.AuthConfig{Username: "bot", Password: "pw"}}
	raw, err := base64.URLEncoding.DecodeString(l.Header())
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]string
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got["username"] != "bot" || got["password"] != "pw" {
		t.Fatalf("header = %s", raw)
	}
	if (Login{}).Header() != "" {
		t.Fatal("anonymous login has a header")
	}
}

func TestDockerConfig_Auths_FoundByHost(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfg := `{"auths": {
		"ghcr.io": {"auth": "` + base64.StdEncoding.EncodeToString([]byte("bot:pw")) + `"},
		"https://index.docker.io/v1/": {"auth": "` + base64.StdEncoding.EncodeToString([]byte("hub:hpw")) + `"}
	}}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	d := DockerConfig{Dir: dir}
	tests := []struct{ ref, user string }{
		{"ghcr.io/acme/api:1", "bot"},
		{"postgres:16", "hub"},
		{"quay.io/x/y", ""},
	}
	for _, tt := range tests {
		l, err := d.Login(tt.ref)
		if err != nil {
			t.Fatalf("%s: %v", tt.ref, err)
		}
		if l.Auth.Username != tt.user || (tt.user == "") != l.Anonymous() {
			t.Fatalf("%s: login = %+v", tt.ref, l)
		}
	}
}

func TestDockerConfig_NoFile_Anonymous(t *testing.T) {
	t.Parallel()
	l, err := DockerConfig{Dir: t.TempDir()}.Login("ghcr.io/acme/api")
	if err != nil || !l.Anonymous() {
		t.Fatalf("login = %+v, err = %v", l, err)
	}
}

func TestFromEnv_Push_MarksBuildLogin(t *testing.T) {
	t.Parallel()
	v := map[string]string{KeyRegistry: "ghcr.io/acme/", KeyUsername: "bot", KeyPassword: "pw"}
	l, err := FromEnv("registry.a", v)
	if err != nil || l.Push {
		t.Fatalf("no PUSH: %+v, %v", l, err)
	}
	v[KeyPush] = "true"
	l, _ = FromEnv("registry.b", v)
	other, _ := FromEnv("registry.a", map[string]string{KeyRegistry: "x.io", KeyUsername: "u", KeyPassword: "p", KeyPush: "true"})
	if got := Pushers([]TeamLogin{l, other, {Env: "registry.c"}}); len(got) != 2 || got[0].Env != "registry.a" {
		t.Errorf("pushers = %+v", got)
	}
	if BuildDir(l.Prefix) != "ghcr.io/acme/displacer" {
		t.Errorf("build dir = %s", BuildDir(l.Prefix))
	}
}
