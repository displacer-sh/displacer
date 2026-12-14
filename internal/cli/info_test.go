package cli

import (
	"testing"

	"displacer.sh/displacer/internal/wire"
)

func TestVersionCell_Builds_Cell(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		build  string
		legacy bool
		c      *wire.Compat
		want   string
	}{
		{"never connected", "", false, nil, "-"},
		{"same", "0.2.0", false, &wire.Compat{State: wire.CompatOK}, "0.2.0"},
		{"older", "0.1.0", false, &wire.Compat{State: wire.CompatOlder}, "0.1.0 (older)"},
		{"legacy", "", true, &wire.Compat{State: wire.CompatOlder}, "legacy (older)"},
		{"unnamed", "", false, &wire.Compat{State: wire.CompatNewer}, "? (newer)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := versionCell(tt.build, tt.legacy, tt.c); got != tt.want {
				t.Errorf("versionCell = %q, want %q", got, tt.want)
			}
		})
	}
}
