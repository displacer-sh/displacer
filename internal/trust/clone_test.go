package trust

import (
	"reflect"
	"testing"
)

func TestClone_ApplyToClone_OriginalUnchanged(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	before := f.s.Clone()
	if !reflect.DeepEqual(before, f.s) {
		t.Fatal("clone differs from the original")
	}

	c := f.s.Clone()
	seq, hash := c.Head()
	steps := []struct {
		kind string
		body any
	}{
		{KindPersonRemove, PersonRemoveBody{ID: f.member}},
		{KindMachineTags, MachineTagsBody{Name: "devbox", Tags: []string{"gpu"}}},
		{KindControlRemove, ControlRemoveBody{Key: f.ctl.ID()}},
		{KindPolicy, PolicyBody{Document: "changed"}},
		{KindEnvRemove, EnvRemoveBody{Name: "dev"}},
	}
	for _, st := range steps {
		r, err := Sign(f.admin, "team-1", seq+1, hash, st.kind, st.body, f.now)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Apply(r); err != nil {
			t.Fatalf("apply %s to clone: %v", st.kind, err)
		}
		seq, hash = c.Head()
	}
	if !reflect.DeepEqual(before, f.s) {
		t.Fatal("applying to the clone changed the original")
	}
	if _, ok := f.s.Person(f.member); !ok {
		t.Fatal("original lost the member")
	}
	if m, _ := f.s.Machine("devbox"); len(m.Tags) != 1 || m.Tags[0] != "env:dev" {
		t.Fatalf("original machine tags = %v", m.Tags)
	}
}
