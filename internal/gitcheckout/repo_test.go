package gitcheckout

import (
	"log/slog"
	"testing"

	"displacer.sh/displacer/internal/wire"
)

func TestValidRepo_Names_AcceptedOrRefused(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		want bool
	}{
		{"acme/api", true},
		{"Acme-Co/api.go_v2", true},
		{"acme/.github", true},
		{"acme", false},
		{"acme/", false},
		{"/api", false},
		{"acme/api/extra", false},
		{"acme/..", false},
		{"acme/.", false},
		{"acme/api.", false},
		{"ac.me/api", false},
		{"acme/a b", false},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			if got := ValidRepo(tt.in); got != tt.want {
				t.Errorf("ValidRepo(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestValidBranch_Names_AcceptedOrRefused(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		want bool
	}{
		{"main", true},
		{"release/1.2", true},
		{"", false},
		{"-x", false},
		{"/main", false},
		{"a..b", false},
		{"main.lock", false},
		{"main/", false},
		{"a//b", false},
		{"a:b", false},
		{"a b", false},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			if got := validBranch(tt.in); got != tt.want {
				t.Errorf("validBranch(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestManagerMoved_QueueFull_NeverBlocks(t *testing.T) {
	t.Parallel()
	m := New(Options{Dir: t.TempDir(), Log: slog.New(slog.DiscardHandler)})
	for range cap(m.moved) + 10 {
		m.Moved(wire.RepoHead{Repo: "acme/api"})
	}
	if len(m.moved) != cap(m.moved) {
		t.Fatalf("queued %d, want %d", len(m.moved), cap(m.moved))
	}
}
