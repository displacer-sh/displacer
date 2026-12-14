package team

import "testing"

// acme is the machine's team, for Open.
func acme() string { return "acme" }

func TestForget_Owner_DropsTheirsAndKeepsRolesForDropMember(t *testing.T) {
	t.Parallel()
	st, err := Open(t.TempDir(), acme)
	if err != nil {
		t.Fatal(err)
	}
	const alice, bob = "a11ce0000000", "b0b000000000"
	k := Key{Team: "acme", Project: "demo", Service: "db"}
	for _, o := range []string{alice, bob} {
		if _, _, err := st.Bind(k, o, o+".demo", "app", "postgres"); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.PutBase(Base{Team: "acme", Project: "web", ID: BaseID("acme", "web")}); err != nil {
		t.Fatal(err)
	}
	if err := st.BindBase(alice+".web", Base{Team: "acme", Project: "web"}); err != nil {
		t.Fatal(err)
	}
	n, err := st.Forget(alice)
	if err != nil || n != 2 {
		t.Fatalf("Forget = %d, %v; want 2 bindings", n, err)
	}
	if len(st.BindingsOf(alice)) != 0 || len(st.BaseBindingsOf(alice)) != 0 {
		t.Errorf("alice stays: %v %v", st.BindingsOf(alice), st.BaseBindingsOf(alice))
	}
	if len(st.ServersOf(alice)) != 1 {
		t.Error("alice's role went before DropMember")
	}
	if err := st.DropMember(k, alice); err != nil || len(st.ServersOf(alice)) != 0 {
		t.Errorf("DropMember: %v, servers %d", err, len(st.ServersOf(alice)))
	}
	if len(st.BindingsOf(bob)) != 1 || len(st.ServersOf(bob)) != 1 {
		t.Error("bob lost his place")
	}
	if n, err := st.Forget(alice); n != 0 || err != nil {
		t.Errorf("second Forget = %d, %v", n, err)
	}
}

func TestBoundBase_MachineTeam_OnlyWhileItIsTheBasesTeam(t *testing.T) {
	t.Parallel()
	team := "acme"
	st, err := Open(t.TempDir(), func() string { return team })
	if err != nil {
		t.Fatal(err)
	}
	b := Base{Team: "acme", Project: "web", ID: BaseID("acme", "web")}
	if err := st.PutBase(b); err != nil {
		t.Fatal(err)
	}
	if err := st.BindBase("a11ce0000000.web", b); err != nil {
		t.Fatal(err)
	}
	if _, ok := st.BoundBase("a11ce0000000.web"); !ok {
		t.Fatal("not bound on the base's team")
	}
	for _, other := range []string{"globex", ""} {
		team = other
		if _, ok := st.BoundBase("a11ce0000000.web"); ok {
			t.Errorf("bound while the machine's team is %q", other)
		}
	}
}
