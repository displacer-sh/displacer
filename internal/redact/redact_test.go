package redact

import (
	"strings"
	"testing"
)

func TestKey_Names_SecretOrNot(t *testing.T) {
	t.Parallel()
	tests := []struct {
		key  string
		want bool
	}{
		{"token", true},
		{"hub_token", true},
		{"HubToken", true},
		{"password", true},
		{"db.password", true},
		{"secret", true},
		{"code", true},
		{"words", true},
		{"api_key", true},
		{"exit_code", false},
		{"err", false},
		{"project", false},
		{"fingerprint", false},
		{"url", false},
	}
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			if got := Key(tt.key); got != tt.want {
				t.Fatalf("Key(%q) = %v, want %v", tt.key, got, tt.want)
			}
		})
	}
}

func TestString_Texts_SecretsMasked(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, in string
		gone     []string // must not be in the output
		kept     []string // must still be there
	}{
		{"plain text", "link up node=pg path=p2p", nil, []string{"link up node=pg path=p2p"}},
		{"url credentials", `Get "https://alice:hunter2@releases.example.com/m.json": EOF`,
			[]string{"alice", "hunter2"}, []string{"releases.example.com/m.json", "EOF"}},
		{"signed url", "GET https://bucket.s3.amazonaws.com/agent?X-Amz-Signature=abc123&X-Amz-Expires=60: 403",
			[]string{"abc123"}, []string{"bucket.s3.amazonaws.com/agent", "403"}},
		{"key=value", "psql: PGPASSWORD=s3cret failed; access_token=tok123 used",
			[]string{"s3cret", "tok123"}, []string{"PGPASSWORD=" + Mask, "failed"}},
		{"bearer", "Authorization: Bearer abcdefghijklmnop", []string{"abcdefghijklmnop"}, []string{"Bearer " + Mask}},
		{"prose with a colon", "fetch the manifest's signature: GET failed", nil, []string{"signature: GET failed"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := String(tt.in)
			for _, g := range tt.gone {
				if strings.Contains(got, g) {
					t.Errorf("%q still has %q", got, g)
				}
			}
			for _, k := range tt.kept {
				if !strings.Contains(got, k) {
					t.Errorf("%q lost %q", got, k)
				}
			}
		})
	}
}

func TestURL_Forms_Masked(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"https://example.com/x/manifest.json", "https://example.com/x/manifest.json"},
		{"https://u:p@example.com/m", "https://REDACTED@example.com/m"},
		{"https://example.com/m?sig=abc&v=1#frag", "https://example.com/m?sig=REDACTED&v=REDACTED"},
		{"not a url", "not a url"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			if got := URL(tt.in); got != tt.want {
				t.Fatalf("URL(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}
