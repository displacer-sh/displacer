package kube

import "testing"

func TestProviderOf_Schemes_HostMarkKeys(t *testing.T) {
	tests := []struct {
		id, want string
	}{
		{"digitalocean://412345678", "digitalocean"},
		{"aws:///us-east-1a/i-0abc", "aws"},
		{"gce://proj/us-central1-a/node-1", "googlecloud"},
		{"hcloud://1234567", "hetzner"},
		{"linode://123", "akamai"},
		{"k3s://node-1", ""},
		{"kind://docker/kind/kind-control-plane", ""},
		{"", ""},
		{"digitalocean", ""},
	}
	for _, tt := range tests {
		if got := providerOf(tt.id); got != tt.want {
			t.Errorf("providerOf(%q) = %q, want %q", tt.id, got, tt.want)
		}
	}
}
