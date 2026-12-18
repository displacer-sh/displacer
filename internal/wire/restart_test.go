package wire

import "testing"

func TestParseRestart_Policies_NameLimitOrError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		policy   string
		name     string
		limit    int
		wantErr  bool
		runsOnce bool
	}{
		{"", RestartUnlessStopped, 0, false, false},
		{"unless-stopped", RestartUnlessStopped, 0, false, false},
		{"always", RestartAlways, 0, false, false},
		{"no", RestartNo, 0, false, true},
		{"on-failure", RestartOnFailure, 0, false, true},
		{"on-failure:5", RestartOnFailure, 5, false, true},
		{"on-failure:x", "", 0, true, false},
		{"on-failure:-1", "", 0, true, false},
		{"always:3", "", 0, true, false},
		{"sometimes", "", 0, true, false},
	}
	for _, tt := range tests {
		name, limit, err := ParseRestart(tt.policy)
		if name != tt.name || limit != tt.limit || (err != nil) != tt.wantErr {
			t.Errorf("ParseRestart(%q) = %q, %d, %v; want %q, %d, error %v", tt.policy, name, limit, err, tt.name, tt.limit, tt.wantErr)
		}
		if got := RunsOnce(tt.policy); got != tt.runsOnce {
			t.Errorf("RunsOnce(%q) = %v, want %v", tt.policy, got, tt.runsOnce)
		}
	}
}
