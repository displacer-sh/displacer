package registry

import "testing"

func TestCanonicalRef_Refs_DockerShortForm(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"postgres", "postgres:latest"},
		{"docker.io/library/postgres:latest", "postgres:latest"},
		{"ghcr.io/acme/api:1", "ghcr.io/acme/api:1"},
		{"NOT A REF", "NOT A REF"},
	}
	for _, tt := range tests {
		if got := CanonicalRef(tt.in); got != tt.want {
			t.Errorf("CanonicalRef(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestHubNamespace_Refs_AccountOrEmpty(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"postgres:16", "library"},
		{"acme/api", "acme"},
		{"ghcr.io/acme/api", ""},
		{"NOT A REF", ""},
	}
	for _, tt := range tests {
		if got := HubNamespace(tt.in); got != tt.want {
			t.Errorf("HubNamespace(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestIsEnv_Names_NeedPrefixAndMore(t *testing.T) {
	t.Parallel()
	tests := []struct {
		env  string
		want bool
	}{
		{"registry.acme", true},
		{"registry.", false},
		{"prod", false},
	}
	for _, tt := range tests {
		if got := IsEnv(tt.env); got != tt.want {
			t.Errorf("IsEnv(%q) = %v, want %v", tt.env, got, tt.want)
		}
	}
}
