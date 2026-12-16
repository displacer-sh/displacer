package controller

import (
	"context"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/instance"
)

func jobProject() *compose.Project {
	p := testProject("db", "server", "state", "web")
	p.Services["state"].JobFor = []string{"server", "web"}
	return p
}

func TestPlan_Job_FollowsItsParent(t *testing.T) {
	t.Parallel()
	c := New(Deps{Project: jobProject(), Nodes: fakeNodes{local: "laptop"}, Remote: "devbox"})
	// the job's own entry (from .displacer.yaml, say) says devbox; server runs here
	c.placement = map[string]string{"db": "devbox", "server": "laptop", "state": "devbox", "web": "devbox"}
	p := c.plan()
	if !p.slots[slot("laptop", "state")].real || p.slots[slot("devbox", "state")].real {
		t.Fatalf("state's slots %+v / %+v, want real on laptop only", p.slots[slot("laptop", "state")], p.slots[slot("devbox", "state")])
	}
	c.mu.Lock()
	notes := c.followParents()
	c.mu.Unlock()
	if c.placement["state"] != "laptop" {
		t.Errorf("placement written back %q", c.placement["state"])
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "web on devbox") {
		t.Errorf("notes %v, want web named as split from its job", notes)
	}
}

func TestPlan_Job_ForkedWithItsParent(t *testing.T) {
	t.Parallel()
	nodes := fakeNodes{local: "laptop"}
	base := New(Deps{Project: jobProject(), Nodes: nodes, Remote: "devbox"})
	base.placement = map[string]string{"db": "devbox", "server": "devbox", "state": "devbox", "web": "devbox"}
	o := New(Deps{Project: jobProject(), Base: base, Nodes: nodes,
		Identity: instance.Identity{Project: "demo", Instance: "feat"}})
	o.placement = map[string]string{"server": "laptop"}
	o.forks = map[string]bool{"server": true}
	p := o.plan()
	if w := p.slots[slot("laptop", "state")]; !w.real {
		t.Errorf("state in the overlay %+v, want its own, beside its forked server", w)
	}
}

func TestPlace_Job_Refused(t *testing.T) {
	t.Parallel()
	c := New(Deps{Project: jobProject(), Nodes: fakeNodes{local: "laptop"}, Remote: "devbox"})
	_, err := c.Place(context.Background(), "state", "devbox")
	if err == nil || !strings.Contains(err.Error(), "place server instead") {
		t.Errorf("err %v", err)
	}
}

func netProject() *compose.Project {
	p := testProject("dashboard", "server")
	p.Services["dashboard"].NetworkOf = "server"
	p.Services["dashboard"].DependsOn = []string{"server"}
	return p
}

func TestPlan_NetworkOf_FollowsItsService(t *testing.T) {
	t.Parallel()
	c := New(Deps{Project: netProject(), Nodes: fakeNodes{local: "laptop"}, Remote: "devbox"})
	c.placement = map[string]string{"server": "devbox", "dashboard": "laptop"}
	p := c.plan()
	if !p.slots[slot("devbox", "dashboard")].real || p.slots[slot("laptop", "dashboard")].real {
		t.Fatalf("dashboard's slots %+v / %+v, want real on devbox only", p.slots[slot("devbox", "dashboard")], p.slots[slot("laptop", "dashboard")])
	}
	c.mu.Lock()
	notes := c.followParents()
	c.mu.Unlock()
	if c.placement["dashboard"] != "devbox" || len(notes) != 0 {
		t.Errorf("placement %q, notes %v", c.placement["dashboard"], notes)
	}
	if c.mayMove("dashboard") {
		t.Error("advice may move dashboard on its own")
	}
	if spec := SpecFor(c.proj, "demo", "dashboard"); spec.NetworkOf != "server" {
		t.Errorf("spec NetworkOf %q", spec.NetworkOf)
	}
}

func TestPlace_NetworkOf_RefusedOnItsOwn(t *testing.T) {
	t.Parallel()
	c := New(Deps{Project: netProject(), Nodes: fakeNodes{local: "laptop"}, Remote: "devbox"})
	_, err := c.Place(context.Background(), "dashboard", "devbox")
	if err == nil || !strings.Contains(err.Error(), "dashboard shares server's network (network_mode: service:server), so it runs wherever server does; place server instead") {
		t.Errorf("err %v", err)
	}
}
