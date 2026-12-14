package wire

import "testing"

func TestForgetBuilds_Matches_OnlyGoneInstancesOfThisProject(t *testing.T) {
	t.Parallel()
	p := ForgetBuilds{Prefix: "displacer-demo-", Services: []string{"api", "web-ui"},
		Live:   []string{"displacer-demo-api:dev", "displacer-demo-feat-a-api:dev"},
		Others: []string{"displacer-demo-x-"}}
	tests := []struct {
		tag  string
		want bool
	}{
		{"displacer-demo-gone-api:dev", true},
		{"displacer-demo-gone-two-web-ui:dev", true},
		{"displacer-demo-api:dev", false},        // the base
		{"displacer-demo-feat-a-api:dev", false}, // a live worktree
		{"displacer-demo-x-api:dev", false},      // project demo-x's base
		{"displacer-demo-x-feat-api:dev", false}, // and its worktree
		{"displacer-demo-gone-db:dev", false},    // not a built service
		{"displacer-demox-gone-api:dev", false},  // another project
		{"displacer-demo-gone-api:v2", false},    // not displacer's tag
		{"postgres:16", false},
	}
	for _, tt := range tests {
		if got := p.Matches(tt.tag); got != tt.want {
			t.Errorf("%s: %v, want %v", tt.tag, got, tt.want)
		}
	}
}
