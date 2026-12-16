package cli

import (
	"errors"
	"fmt"
	"testing"

	"displacer.sh/displacer/internal/release"
	"displacer.sh/displacer/internal/selfupdate"
	"displacer.sh/displacer/internal/wire"
)

func TestUpdateResult_Outcomes_ForTheWire(t *testing.T) {
	t.Parallel()
	offered := selfupdate.Plan{Manifest: release.Manifest{Version: "0.3.0"}}
	tests := []struct {
		name    string
		plan    selfupdate.Plan
		err     error
		want    string // outcome; "" for an error
		reason  bool
		offered string
	}{
		{"current", offered, fmt.Errorf("0.3.0 is %w", release.ErrUpToDate), wire.UpdateCurrent, false, "0.3.0"},
		{"a release to take", offered, nil, wire.UpdateAvailable, false, "0.3.0"},
		{"a refused release", offered, fmt.Errorf("x: %w", release.ErrDowngrade), wire.UpdateRefused, true, "0.3.0"},
		{"a channel that can't be read", selfupdate.Plan{}, errors.New("fetch the manifest: refused"), "", false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := updateResult(tt.plan, tt.err)
			if tt.want == "" {
				if err == nil {
					t.Fatalf("updateResult = %+v, want an error", got)
				}
				return
			}
			if err != nil || got.Outcome != tt.want || (got.Reason != "") != tt.reason || got.Offered != tt.offered || got.From == "" {
				t.Fatalf("updateResult = %+v, %v; want %s", got, err, tt.want)
			}
		})
	}
}

func TestAgentUpdates_NoChannel_NoHooks(t *testing.T) {
	t.Parallel()
	var up *selfUpdates
	if u, r := up.hooks(func() string { return "" }); u != nil || r != nil {
		t.Fatal("hooks with no channel; the runtime must say there's none")
	}
	broken := &selfUpdates{what: "agent", broken: release.ErrNoKeys}
	if _, _, err := broken.now(t.Context(), wire.UpdateParams{}, ""); !errors.Is(err, release.ErrNoKeys) {
		t.Fatalf("now = %v, want why the channel doesn't work", err)
	}
	if s := broken.status(); s == nil || s.Error == "" {
		t.Fatalf("status = %+v, want the reason", s)
	}
}
