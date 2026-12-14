package controller

import (
	"encoding/json"
	"testing"
)

func TestUpgrade_OlderLines_ReadStructure(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		line string
		want Event
	}{
		{"words only: moving", `{"time":"2026-12-01T10:00:00Z","project":"shop","message":"api: moving to devbox"}`,
			Event{Kind: KindMove, Service: "api", To: "devbox", Outcome: OutcomeStarted}},
		{"words only: now on", `{"time":"2026-12-01T10:00:00Z","project":"shop","message":"api: now on devbox (3.1s)"}`,
			Event{Kind: KindMove, Service: "api", To: "devbox", Outcome: OutcomeDone}},
		{"words only: move failed", `{"time":"2026-12-01T10:00:00Z","project":"shop","message":"db: move failed (copy): disk full; going back to laptop"}`,
			Event{Kind: KindMove, Service: "db", Step: "copy", Error: "disk full", Outcome: OutcomeFailed}},
		{"words only: agent", `{"time":"2026-12-01T10:00:00Z","project":"shop.x","message":"coding agent claude-code connected"}`,
			Event{Kind: KindCoding, Agent: "claude-code", Outcome: OutcomeStarted}},
		{"words only: building", `{"time":"2026-12-01T10:00:00Z","project":"shop","message":"building web on laptop"}`,
			Event{Kind: KindBuild, Service: "web", To: "laptop", Outcome: OutcomeStarted}},
		{"words only: a problem", `{"time":"2026-12-01T10:00:00Z","project":"shop","message":"route for api:80 unavailable: busy"}`,
			Event{Kind: KindNote, Outcome: OutcomeFailed}},
		{"words only: a link", `{"time":"2026-12-01T10:00:00Z","message":"linked to agent devbox (direct)"}`,
			Event{Kind: KindLink}},
		{"a lifecycle state", `{"time":"2026-12-01T10:00:00Z","project":"shop","message":"up failed: x","state":"failed"}`,
			Event{Kind: KindState, State: StateFailed, Outcome: OutcomeFailed}},
		{"the change object", `{"time":"2026-12-01T10:00:00Z","project":"shop","message":"api: fork failed: boom","change":{"kind":"fork","service":"api","to":"devbox","outcome":"failed"}}`,
			Event{Kind: KindFork, Service: "api", To: "devbox", Outcome: OutcomeFailed, Error: "boom"}},
		{"a call", `{"time":"2026-12-01T10:00:00Z","project":"shop","message":"x","call":{"agent":"codex","tool":"displacer_status","ms":3}}`,
			Event{Kind: KindCall, Agent: "codex"}},
		{"already structured", `{"time":"2026-12-01T10:00:00Z","project":"shop","message":"api is running on devbox","kind":"running","service":"api","to":"devbox"}`,
			Event{Kind: KindRunning, Service: "api", To: "devbox"}},
		{"unknown fields", `{"time":"2026-12-01T10:00:00Z","node":"laptop","message":"daemon started","later":{"x":1}}`,
			Event{Kind: KindNote}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var e Event
			if err := json.Unmarshal([]byte(tt.line), &e); err != nil {
				t.Fatal(err)
			}
			got := Upgrade(e)
			got.Time, got.Project, got.Message, got.Call = tt.want.Time, tt.want.Project, tt.want.Message, nil
			if got != tt.want {
				t.Fatalf("Upgrade = %+v, want %+v", got, tt.want)
			}
		})
	}
}
