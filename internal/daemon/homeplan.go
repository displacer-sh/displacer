package daemon

import (
	"context"
	"fmt"
	"strings"

	"displacer.sh/displacer/internal/controller"
)

// Going offline one project at a time. A project's worktrees may each run
// forks of their own on servers, and bringing all of them here at once can
// swamp a laptop. So before going home the daemon says what each choice
// would bring: the base only, the base and the worktree asked from, or
// every worktree. It asks (Ask) only when a worktree's forks would come
// too; otherwise there is nothing to choose.

// HomePlan is what going offline would bring to this machine for one
// project, and the choices to put to the person first.
type HomePlan struct {
	Project string `json:"project"`
	// Current is the worktree's instance the plan was asked from, when
	// it's one; HomeWorktree brings it with the base.
	Current string `json:"current,omitempty"`
	// Ask is set when worktrees' forks would come too: which instances
	// come is the person's call, so ask before going home.
	Ask bool `json:"ask"`
	// Choices is what each scope brings, the smallest first. Without
	// Ask it's the one choice, HomeAll.
	Choices []HomeChoice `json:"choices"`
}

// HomeChoice is one scope of going home and what it would cost here.
type HomeChoice struct {
	// Scope is controller.HomeBase, HomeWorktree or HomeAll.
	Scope string `json:"scope"`
	// Label says what comes, for a prompt: "the base only".
	Label string `json:"label"`
	// Instances is the instances that come, the base first.
	Instances []string `json:"instances"`
	// Containers is how many services would start here.
	Containers int `json:"containers"`
	// Memory is the sum of their memory limits, in bytes.
	Memory int64 `json:"memory"`
	// Unlimited is how many of them name no memory limit.
	Unlimited int `json:"unlimited,omitempty"`
	// Waiting is the instances that aren't running, whose cost isn't known.
	Waiting int `json:"waiting,omitempty"`
	// Cost says the above in a line: "4 containers, 3.0 GiB of memory limits".
	Cost string `json:"cost"`
}

// HomePlan is what going offline would bring here for instance id's
// project, scope by scope.
func (d *Daemon) HomePlan(_ context.Context, id string) (HomePlan, error) {
	targets, err := d.homeTargets(id, false)
	if err != nil {
		return HomePlan{}, err
	}
	costs, waiting := map[string]controller.HomeCost{}, map[string]bool{}
	d.mu.Lock()
	for _, t := range targets {
		p := d.projects[t]
		switch {
		case p == nil:
		case p.state == "waiting":
			waiting[t] = true
		case p.ctl != nil:
			costs[t] = p.ctl.HomeCost()
		}
	}
	d.mu.Unlock()
	return PlanHome(id, targets, costs, waiting), nil
}

// PlanHome works out the plan for instance id's project from each
// target's cost, or waiting when it isn't running. Targets are the
// project's instances, bases first.
func PlanHome(id string, targets []string, costs map[string]controller.HomeCost, waiting map[string]bool) HomePlan {
	project, _, _ := strings.Cut(id, ".")
	plan := HomePlan{Project: project}
	if _, ok := costs[id]; id != project && (ok || waiting[id]) {
		plan.Current = id
	}
	var bases, overlays []string
	for _, t := range targets {
		if strings.Contains(t, ".") {
			overlays = append(overlays, t)
			if waiting[t] || len(costs[t].Services) > 0 {
				plan.Ask = true
			}
		} else {
			bases = append(bases, t)
		}
	}
	choice := func(scope, label string, instances []string) HomeChoice {
		return homeChoice(scope, label, instances, costs, waiting)
	}
	all := choice(controller.HomeAll, "every worktree", targets)
	if !plan.Ask {
		all.Label = "the project"
		plan.Choices = []HomeChoice{all}
		return plan
	}
	plan.Choices = append(plan.Choices, choice(controller.HomeBase, "the base only", bases))
	if plan.Current != "" {
		_, wt, _ := strings.Cut(plan.Current, ".")
		plan.Choices = append(plan.Choices, choice(controller.HomeWorktree, "the base and worktree "+wt,
			append(append([]string{}, bases...), plan.Current)))
	}
	all.Label = fmt.Sprintf("the base and every worktree (%d)", len(overlays))
	plan.Choices = append(plan.Choices, all)
	return plan
}

// homeChoice adds up what bringing instances here would cost.
func homeChoice(scope, label string, instances []string, costs map[string]controller.HomeCost, waiting map[string]bool) HomeChoice {
	c := HomeChoice{Scope: scope, Label: label, Instances: instances}
	for _, t := range instances {
		hc := costs[t]
		if waiting[t] {
			c.Waiting++
			continue
		}
		c.Containers += len(hc.Services)
		c.Memory += hc.Memory
		c.Unlimited += hc.Unlimited
	}
	c.Cost = costLine(c)
	return c
}

// costLine says what a choice brings in a line.
func costLine(c HomeChoice) string {
	if c.Containers == 0 && c.Waiting == 0 {
		return "nothing new: it already runs here"
	}
	var parts []string
	if c.Containers > 0 {
		s := plural(c.Containers, "container")
		switch {
		case c.Unlimited == c.Containers:
			s += ", no memory limits set"
		case c.Unlimited > 0:
			s += fmt.Sprintf(", %s of memory limits (%d with none)", memLimit(c.Memory), c.Unlimited)
		default:
			s += fmt.Sprintf(", %s of memory limits", memLimit(c.Memory))
		}
		parts = append(parts, s)
	}
	if c.Waiting > 0 {
		parts = append(parts, plural(c.Waiting, "stopped instance")+" whose size isn't known")
	}
	return strings.Join(parts, "; ")
}

// memLimit says a sum of memory limits, in binary units as compose's
// mem_limit is: 512 MiB, 1.5 GiB.
func memLimit(b int64) string {
	if b < 1<<30 {
		return fmt.Sprintf("%d MiB", b>>20)
	}
	return fmt.Sprintf("%.1f GiB", float64(b)/(1<<30))
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// scoped keeps the targets a scope brings: the bases, and with
// HomeWorktree the instance asked from, or every target with HomeAll.
func scoped(targets []string, id, scope string) ([]string, error) {
	switch scope {
	case "", controller.HomeAll:
		return targets, nil
	case controller.HomeBase, controller.HomeWorktree:
	default:
		return nil, fmt.Errorf("unknown scope %q: use base, worktree or all", scope)
	}
	var out []string
	for _, t := range targets {
		if !strings.Contains(t, ".") || (scope == controller.HomeWorktree && t == id) {
			out = append(out, t)
		}
	}
	return out, nil
}
