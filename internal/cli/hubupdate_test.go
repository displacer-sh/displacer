package cli

import (
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/release"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

func TestHubUpdateRPCs_Callers_RefusedOrAnswered(t *testing.T) {
	t.Parallel()
	tokens := mesh.NewFileNodeTokens(filepath.Join(t.TempDir(), "node-tokens.json"))
	tok, err := tokens.Mint("vm", "laptop", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := tokens.Spend("vm", tok); err != nil {
		t.Fatal(err)
	}
	broken := &selfUpdates{what: "hub", broken: release.ErrNoKeys, log: slog.New(slog.DiscardHandler)}
	tests := []struct {
		name   string
		up     *selfUpdates
		shared bool
		caller string
		want   string // in the error
	}{
		{"no channel", nil, false, "laptop", "no release channel"},
		{"a server that joined with a one-time token", broken, false, "vm", "one-time token"},
		{"a channel that doesn't work", broken, false, "laptop", "doesn't work"},
		{"a hub shared by many teams", broken, true, "laptop", "serves more than one team"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rpcs := hubUpdateRPCs(tt.up, tokens, tt.shared)
			_, err := rpcs[wire.MHubUpdate].Serve(t.Context(), &tunnel.Peer{Name: tt.caller}, nil)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("update err = %v, want %q", err, tt.want)
			}
		})
	}
	r, err := hubUpdateRPCs(nil, tokens, false)[wire.MHubRelease].Serve(t.Context(), &tunnel.Peer{Name: "vm"}, nil)
	if err != nil || r.(*wire.ReleaseStatus) != nil {
		t.Fatalf("release with no channel = %v, %v; want null", r, err)
	}
	r, err = hubUpdateRPCs(broken, tokens, true)[wire.MHubRelease].Serve(t.Context(), &tunnel.Peer{Name: "vm"}, nil)
	if s, _ := r.(*wire.ReleaseStatus); err != nil || s == nil || s.Error == "" {
		t.Fatalf("release with a broken channel = %v, %v; want the reason", r, err)
	}
}

func TestReleaseLine_Agents_NamedWithTheirCommand(t *testing.T) {
	t.Parallel()
	newer := &wire.ReleaseStatus{Offered: "0.3.0", Newer: true}
	tests := []struct {
		a    daemon.AgentInfo
		want string
	}{
		{daemon.AgentInfo{Name: "devbox", Release: newer}, "devbox: displacer 0.3.0 is available (`displacer machine update devbox` installs it)"},
		{daemon.AgentInfo{Name: "nyc (hub)", Release: newer}, "the hub nyc: displacer 0.3.0 is available (`displacer hub update` installs it)"},
		{daemon.AgentInfo{Name: "pg", Release: &wire.ReleaseStatus{Offered: "0.3.0"}}, ""},
		{daemon.AgentInfo{Name: "pg"}, ""},
	}
	for _, tt := range tests {
		if got := releaseLine(tt.a); got != tt.want {
			t.Errorf("releaseLine(%s) = %q, want %q", tt.a.Name, got, tt.want)
		}
	}
}
