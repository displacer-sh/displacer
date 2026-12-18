package dockerapi

import (
	"context"
	"testing"

	"github.com/google/go-containerregistry/pkg/authn"

	"displacer.sh/displacer/internal/registry"
)

func TestRefFor_HostAndScopes_ImageRef(t *testing.T) {
	tests := []struct {
		name   string
		host   string
		scopes []string
		want   string
	}{
		{"repository scope", "ghcr.io", []string{"repository:acme/api:pull"}, "ghcr.io/acme/api"},
		{"scope without prefix", "ghcr.io", []string{"acme/api:pull,push"}, "ghcr.io/acme/api"},
		{"docker hub api host", "registry-1.docker.io", []string{"repository:library/alpine:pull"}, "docker.io/library/alpine"},
		{"first scope wins", "quay.io", []string{"repository:a/b:pull", "repository:c/d:pull"}, "quay.io/a/b"},
		{"no scope is any repository", "registry.acme.dev:5000", nil, "registry.acme.dev:5000/" + anyRepo},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := refFor(tt.host, tt.scopes); got != tt.want {
				t.Errorf("refFor = %q, want %q", got, tt.want)
			}
			if !registry.Covers(tt.host, tt.want) && tt.host != "registry-1.docker.io" {
				t.Errorf("%q isn't on %s", tt.want, tt.host)
			}
		})
	}
}

func TestAuthConfigs_Login_CredentialsForTheRequestedRepo(t *testing.T) {
	bot := registry.Login{Source: "test", Auth: authn.AuthConfig{Username: "bot", Password: "pw"}}
	basic := registry.Login{Source: "test", Auth: authn.AuthConfig{Auth: "dXNlcjpzZWNyZXQ="}} // user:secret
	var asked []string
	login := func(ref string) string {
		asked = append(asked, ref)
		switch {
		case registry.Covers("ghcr.io/acme", ref):
			return bot.Header()
		case registry.Covers("registry.acme.dev", ref):
			return basic.Header()
		}
		return ""
	}
	tests := []struct {
		name, host, scope, wantUser, wantPass string
	}{
		{"covered repo", "ghcr.io", "repository:acme/api:pull", "bot", "pw"},
		{"uncovered repo is anonymous", "ghcr.io", "repository:other/x:pull", "", ""},
		{"auth field only", "registry.acme.dev", "", "user", "secret"},
		{"no login is anonymous", "docker.elastic.co", "repository:elasticsearch/elasticsearch:pull", "", ""},
	}
	provide := authConfigs(login)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var scopes []string
			if tt.scope != "" {
				scopes = []string{tt.scope}
			}
			ac, err := provide(context.Background(), tt.host, scopes, nil)
			if err != nil {
				t.Fatal(err)
			}
			if ac.Username != tt.wantUser || ac.Password != tt.wantPass {
				t.Errorf("got %q/%q, want %q/%q (asked %v)", ac.Username, ac.Password, tt.wantUser, tt.wantPass, asked)
			}
		})
	}
	if ac, err := authConfigs(nil)(context.Background(), "ghcr.io", nil, nil); err != nil || ac.Username != "" {
		t.Errorf("nil login = %+v, %v; want anonymous", ac, err)
	}
}

func TestDecodeAuth_Garbage_Error(t *testing.T) {
	for _, h := range []string{"%%%", "bm90IGpzb24="} {
		if _, err := decodeAuth(h); err == nil {
			t.Errorf("decodeAuth(%q) = nil error", h)
		}
	}
}
