package daemon

import (
	"testing"
	"unicode/utf8"

	"displacer.sh/displacer/internal/mesh"
)

func TestDirectReason_HostOfAddress_ResolvesName(t *testing.T) {
	tests := []struct {
		addr, want string
	}{
		{"devbox:7443", "devbox doesn't resolve here"},
		{"devbox.local:7443", "devbox.local doesn't resolve here (an mDNS name: only on its own LAN)"},
		{"[fd00::5]:7443", "fd00::5 doesn't resolve here"},
		{"devbox", "devbox doesn't resolve here"},
	}
	for _, tt := range tests {
		t.Run(tt.addr, func(t *testing.T) {
			if got := directReason(mesh.Attempt{Addr: tt.addr, Err: "lookup x: no such host"}); got != tt.want {
				t.Errorf("directReason(%s) = %q, want %q", tt.addr, got, tt.want)
			}
		})
	}
}

func TestFirstLine_CutInsideARune_StaysUTF8(t *testing.T) {
	tests := []struct {
		s    string
		n    int
		want string
	}{
		{"héllo", 2, "h…"},
		{"héllo", 3, "hé…"},
		{"ok\nmore", 10, "ok"},
		{"short", 10, "short"},
	}
	for _, tt := range tests {
		got := firstLine(tt.s, tt.n)
		if got != tt.want || !utf8.ValidString(got) {
			t.Errorf("firstLine(%q, %d) = %q, want %q", tt.s, tt.n, got, tt.want)
		}
	}
}
