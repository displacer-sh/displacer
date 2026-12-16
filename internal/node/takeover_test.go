package node

import (
	"context"
	"slices"
	"testing"
	"time"

	"displacer.sh/displacer/internal/engine"
)

// TestTakeOver_FormerName_RemovesItsOwnOnly: a laptop renamed from old to
// new clears what it made as old, and leaves another node's containers, an
// owner's, and a newer displacer's alone.
func TestTakeOver_FormerName_RemovesItsOwnOnly(t *testing.T) {
	t.Parallel()
	f, d := newFakeDocker(t)
	r := New(d, "new", nil, Options{ReadyTimeout: time.Second})
	was := New(d, "old", nil, Options{ReadyTimeout: time.Second})
	other := New(d, "devbox", nil, Options{ReadyTimeout: time.Second})
	f.add(was.containerName("demo", "db", "service"), was.labels("demo", "db", "service"), true)
	f.add(was.containerName("demo", "api", "proxy"), was.labels("demo", "api", "proxy"), true)
	f.add(was.containerName("demo.feat", "api", "service"), was.labels("demo.feat", "api", "service"), true)
	f.add(other.containerName("demo", "api", "service"), other.labels("demo", "api", "service"), true)
	owned := was.labels("1a2b3c4d5e6f.demo", "api", "service")
	owned[LabelOwner] = "1a2b3c4d5e6f"
	f.add("dx_1a2b3c4d5e6f.demo_old_api", owned, true)
	newer := engine.Stamp(was.labels("later", "db", "service"))
	newer[engine.LabelSchema] = "99"
	f.add(was.containerName("later", "db", "service"), newer, true)
	for _, n := range []*Runtime{was, other} {
		for _, p := range []string{"demo", "demo.feat"} {
			f.networks[n.netName(p)] = map[string]string{LabelProject: p, LabelNode: n.Name}
		}
	}
	f.volumes["dx_demo_dbdata"] = true

	got, err := r.TakeOver(context.Background(), "old")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Projects, []string{"demo", "demo.feat"}) || got.Containers != 3 || got.Networks != 2 || got.Left != 1 {
		t.Errorf("TakeOver = %+v", got)
	}
	var left []string
	for n := range f.containers {
		left = append(left, n)
	}
	slices.Sort(left)
	want := []string{"dx_1a2b3c4d5e6f.demo_old_api", "dx_demo_devbox_api", "dx_later_old_db"}
	if !slices.Equal(left, want) {
		t.Errorf("containers left = %v, want %v", left, want)
	}
	if len(f.networks) != 2 || f.networks["dx_demo_devbox"] == nil {
		t.Errorf("networks left = %v", f.networks)
	}
	if !f.volumes["dx_demo_dbdata"] {
		t.Error("the volume went")
	}
}

func TestTakeOver_SameOrNoName_DoesNothing(t *testing.T) {
	t.Parallel()
	f, d := newFakeDocker(t)
	r := New(d, "new", nil, Options{ReadyTimeout: time.Second})
	f.add(r.containerName("demo", "db", "service"), r.labels("demo", "db", "service"), true)
	for _, old := range []string{"", "new"} {
		if got, err := r.TakeOver(context.Background(), old); err != nil || got.Containers != 0 {
			t.Errorf("TakeOver(%q) = %+v, %v", old, got, err)
		}
	}
	if len(f.containers) != 1 {
		t.Errorf("containers = %v", f.containers)
	}
}
