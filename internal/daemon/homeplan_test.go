package daemon

import (
	"reflect"
	"testing"

	"displacer.sh/displacer/internal/controller"
)

func TestPlanHome_Worktrees_AsksWithCosts(t *testing.T) {
	targets := []string{"shop", "shop.a", "shop.b"}
	costs := map[string]controller.HomeCost{
		"shop":   {Instance: "shop", Services: []string{"api", "db"}, Memory: 1 << 30, Unlimited: 1},
		"shop.a": {Instance: "shop.a", Services: []string{"api"}, Memory: 512 << 20},
		"shop.b": {Instance: "shop.b"},
	}
	tests := []struct {
		name    string
		id      string
		costs   map[string]controller.HomeCost
		ask     bool
		current string
		scopes  []string
		cost    string
	}{
		{"from a worktree", "shop.a", costs, true, "shop.a", []string{"base", "worktree", "all"},
			"3 containers, 1.5 GiB of memory limits (1 with none)"},
		{"from the base", "shop", costs, true, "", []string{"base", "all"},
			"3 containers, 1.5 GiB of memory limits (1 with none)"},
		{"no forks away", "shop.a", map[string]controller.HomeCost{"shop": costs["shop"], "shop.a": {Instance: "shop.a"}}, false, "shop.a", []string{"all"},
			"2 containers, 1.0 GiB of memory limits (1 with none)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := PlanHome(tt.id, targets, tt.costs, nil)
			if p.Project != "shop" || p.Ask != tt.ask || p.Current != tt.current {
				t.Fatalf("plan = %+v", p)
			}
			var scopes []string
			for _, c := range p.Choices {
				scopes = append(scopes, c.Scope)
			}
			if !reflect.DeepEqual(scopes, tt.scopes) {
				t.Fatalf("scopes = %v, want %v", scopes, tt.scopes)
			}
			if got := p.Choices[len(p.Choices)-1].Cost; got != tt.cost {
				t.Fatalf("all's cost = %q, want %q", got, tt.cost)
			}
		})
	}
}

func TestPlanHome_WaitingWorktree_AsksWithoutSize(t *testing.T) {
	p := PlanHome("shop", []string{"shop", "shop.a"}, map[string]controller.HomeCost{"shop": {Instance: "shop"}}, map[string]bool{"shop.a": true})
	if !p.Ask || p.Choices[0].Cost != "nothing new: it already runs here" {
		t.Fatalf("plan = %+v", p)
	}
	if got := p.Choices[1].Cost; got != "1 stopped instance whose size isn't known" {
		t.Fatalf("all's cost = %q", got)
	}
}

func TestScoped_Scopes_KeepTheirInstances(t *testing.T) {
	targets := []string{"shop", "shop.a", "shop.b"}
	tests := []struct {
		scope, id string
		want      []string
		err       bool
	}{
		{"", "shop.a", targets, false},
		{"all", "shop", targets, false},
		{"base", "shop.a", []string{"shop"}, false},
		{"worktree", "shop.a", []string{"shop", "shop.a"}, false},
		{"worktree", "shop", []string{"shop"}, false},
		{"some", "shop", nil, true},
	}
	for _, tt := range tests {
		got, err := scoped(targets, tt.id, tt.scope)
		if (err != nil) != tt.err || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("scoped(%q, %q) = %v, %v; want %v", tt.id, tt.scope, got, err, tt.want)
		}
	}
}
