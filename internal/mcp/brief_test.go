package mcp

import (
	"strings"
	"testing"

	"displacer.sh/displacer/internal/controller"
)

func TestBrief_Instances_SayWhereServicesRun(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		st      controller.Status
		want    []string
		wantNot []string
	}{
		{
			name: "a base",
			st: controller.Status{Project: "shop", LocalNode: "laptop", EnvFile: "/tmp/shop.env", Services: []controller.ServiceStatus{
				{Service: "api", Node: "laptop"},
				{Service: "db", Node: "pg"},
			}},
			want: []string{
				"project shop runs its compose services",
				"  on this machine: api\n",
				"  on servers: db on pg\n",
				"source /tmp/shop.env",
				"call displacer_need",
			},
			wantNot: []string{"worktree", "forked here"},
		},
		{
			name: "a worktree",
			st: controller.Status{Project: "shop", Instance: "feat-x", Branch: "feat/x", Base: "shop", Dir: "/w/feat-x", LocalNode: "laptop",
				Services: []controller.ServiceStatus{
					{Service: "api", Node: "laptop", Forked: true},
					{Service: "db", Node: "pg"},
				}},
			want:    []string{"worktree feat-x of project shop (branch feat/x)", "directory: /w/feat-x,", "  forked here: api on laptop\n"},
			wantNot: []string{"on servers", "on this machine"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := Brief(tt.st)
			for _, w := range tt.want {
				if !strings.Contains(got, w) {
					t.Errorf("brief lacks %q:\n%s", w, got)
				}
			}
			for _, w := range tt.wantNot {
				if strings.Contains(got, w) {
					t.Errorf("brief has %q:\n%s", w, got)
				}
			}
		})
	}
}
