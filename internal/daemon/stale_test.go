package daemon

import (
	"testing"
	"time"

	"displacer.sh/displacer/internal/controller"
)

func TestStaleOf_Cases_JudgedByWorkAndTime(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	day := 24 * time.Hour
	tests := []struct {
		name   string
		git    *controller.GitStat
		row    MapWorktree
		stale  bool
		reason string
	}{
		{"unknown git", nil, MapWorktree{}, false, ""},
		{"merged, fresh", &controller.GitStat{Touched: ago(30 * time.Minute)}, MapWorktree{}, false, ""},
		{"merged, quiet", &controller.GitStat{Touched: ago(time.Hour)}, MapWorktree{}, true, "Nothing main lacks, untouched for an hour"},
		{"own work, quiet", &controller.GitStat{Ahead: 3, Files: 2, Touched: ago(3 * time.Hour)}, MapWorktree{}, false, ""},
		{"uncommitted, quiet", &controller.GitStat{Files: 1, Touched: ago(2 * time.Hour)}, MapWorktree{}, false, ""},
		{"own work, long quiet", &controller.GitStat{Ahead: 3, Touched: ago(5 * time.Hour)}, MapWorktree{}, true, "Untouched for 5 hours"},
		{"own work, days quiet", &controller.GitStat{Ahead: 3, Touched: ago(20 * day)}, MapWorktree{}, true, "Untouched for 20 days"},
		{"agent at work", &controller.GitStat{Touched: ago(20 * day)}, MapWorktree{Agent: &MapAgent{Name: "x"}}, false, ""},
		{"busy", &controller.GitStat{Touched: ago(20 * day)}, MapWorktree{Live: true}, false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stale, reason := staleOf(controller.Status{Git: tt.git}, tt.row, now)
			if stale != tt.stale || reason != tt.reason {
				t.Errorf("staleOf = %v %q, want %v %q", stale, reason, tt.stale, tt.reason)
			}
		})
	}
}
