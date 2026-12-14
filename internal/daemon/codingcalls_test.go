package daemon

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/controller"
)

func TestCallMessage_Calls_Words(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		c    controller.Call
		want string
	}{
		{name: "no args", c: controller.Call{Agent: "Claude Code", Tool: "displacer_status", Ms: 180},
			want: "coding agent Claude Code called displacer_status (180ms)"},
		{name: "args in order", c: controller.Call{Agent: "x", Tool: "displacer_need", Args: map[string]any{"service": "db", "intent": "edit"}, Ms: 1500},
			want: "coding agent x called displacer_need intent=edit service=db (1.5s)"},
		{name: "an error", c: controller.Call{Agent: "x", Tool: "displacer_redeploy", Error: "exited 1", Ms: 34100},
			want: "coding agent x called displacer_redeploy (34.1s): error: exited 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := callMessage(tt.c); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBoundArgs_Args_ScalarsShort(t *testing.T) {
	t.Parallel()
	got := boundArgs(map[string]any{"service": "api", "n": 3.0, "ok": true, "nested": map[string]any{"a": 1},
		"long": strings.Repeat("x", 200) + "\nsecond"})
	if len(got) != 4 || got["nested"] != nil || len(got["long"].(string)) > 84 || got["service"] != "api" {
		t.Errorf("got %v", got)
	}
	if boundArgs(map[string]any{"nested": []any{}}) != nil {
		t.Error("no scalars should be nil")
	}
}

func TestHandleCodingCall_Agents_PublishesOrRefuses(t *testing.T) {
	tests := []struct {
		name string
		path string
		code int
		tool string // the event's, "" for none
	}{
		{name: "an attached agent's call is an event", path: "/v1/coding/1/call", code: http.StatusOK, tool: "displacer_logs"},
		{name: "an unknown agent is refused", path: "/v1/coding/9/call", code: http.StatusBadRequest},
		{name: "a bad id is refused", path: "/v1/coding/x/call", code: http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := testDaemon(t)
			d.coding.add(CodingAgent{Client: "claude-code", Dir: t.TempDir()})
			mux := http.NewServeMux()
			d.registerCodingCalls(mux)
			w := httptest.NewRecorder()
			body := `{"tool":"displacer_logs","args":{"service":"api"},"result":"200 lines\nmore","ms":240}`
			mux.ServeHTTP(w, httptest.NewRequest("POST", tt.path, strings.NewReader(body)))
			if w.Code != tt.code {
				t.Fatalf("code %d, want %d: %s", w.Code, tt.code, w.Body)
			}
			evs := d.RecentEvents("")
			if tt.tool == "" {
				if len(evs) != 0 {
					t.Errorf("events %+v", evs)
				}
				return
			}
			if len(evs) != 1 || evs[0].Call == nil || evs[0].Call.Tool != tt.tool || evs[0].Call.Result != "200 lines" ||
				evs[0].Call.Agent == "" {
				t.Errorf("events %+v", evs)
			}
		})
	}
}
