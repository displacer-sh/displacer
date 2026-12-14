package controller

import "testing"

func TestServingNode_MoveInProgress_StaysOnOldNodeUntilNewOneRuns(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		running map[string]bool
		want    string
	}{
		{"before the move starts it", map[string]bool{"laptop/web": true}, "laptop"},
		{"running on the new node", map[string]bool{"laptop/web": true, "devbox/web": true}, "devbox"},
		{"old copy gone too", map[string]bool{"devbox/web": true}, "devbox"},
		{"running nowhere (a redeploy)", map[string]bool{"laptop/api": true}, "devbox"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := New(Deps{Project: testProject("api", "web"), Nodes: fakeNodes{local: "laptop"}})
			c.placement = map[string]string{"web": "devbox", "api": "laptop"}
			c.running = tt.running
			if got := c.servingNode("web"); got != tt.want {
				t.Errorf("servingNode = %q, want %q", got, tt.want)
			}
		})
	}
}
