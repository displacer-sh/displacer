package daemon

import (
	"encoding/json"
	"testing"
	"time"
)

// POST /v1/prefs takes looked as true (older clients: everything, now) or
// as {project: time}, "" being every project.
func TestPrefsLooked_TrueOrByProject_Applied(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 12, 10, 4, 5, 0, time.UTC)
	tests := []struct {
		name     string
		body     string
		wantLast time.Time
		wantShop time.Time
	}{
		{"true", `{"looked":true}`, now, time.Time{}},
		{"false", `{"looked":false}`, time.Time{}, time.Time{}},
		{"a project", `{"looked":{"shop":"2026-12-12T09:00:00Z"}}`, time.Time{}, now.Add(-64*time.Minute - 5*time.Second)},
		{"every project", `{"looked":{"":"2026-12-12T09:00:00Z"}}`, now.Add(-64*time.Minute - 5*time.Second), time.Time{}},
		{"in the future: now", `{"looked":{"shop":"2030-01-01T00:00:00Z"}}`, time.Time{}, now},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var c PrefsChange
			if err := json.Unmarshal([]byte(tt.body), &c); err != nil {
				t.Fatal(err)
			}
			p, err := Prefs{}.apply(c, now)
			if err != nil {
				t.Fatal(err)
			}
			if !p.LastLooked.Equal(tt.wantLast) || !p.Looked["shop"].Equal(tt.wantShop) {
				t.Fatalf("prefs = %+v", p)
			}
		})
	}
	var c PrefsChange
	if err := json.Unmarshal([]byte(`{"looked":"yes"}`), &c); err == nil {
		t.Error("looked \"yes\" accepted")
	}
}

func TestPrefsLookedAt_Later_OfOwnAndEverything(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	p := Prefs{LastLooked: t0, Looked: map[string]time.Time{"shop": t0.Add(time.Hour), "atlas": t0.Add(-time.Hour)}}
	for project, want := range map[string]time.Time{"shop": t0.Add(time.Hour), "atlas": t0, "ledger": t0} {
		if got := p.LookedAt(project); !got.Equal(want) {
			t.Errorf("LookedAt(%s) = %v, want %v", project, got, want)
		}
	}
}
