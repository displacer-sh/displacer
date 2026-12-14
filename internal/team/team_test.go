package team

import "testing"

func TestSlug_Names_ValidNameElseID(t *testing.T) {
	t.Parallel()
	tests := []struct{ id, name, want string }{
		{"3f9c0a1b2c3d4e5f", "Acme", "acme"},
		{"3f9c0a1b2c3d4e5f", "Acme Inc", "3f9c0a1b2c3d"},
		{"3f9c", "", "3f9c"},
		{"", "acme", ""},
	}
	for _, tt := range tests {
		if got := Slug(tt.id, tt.name); got != tt.want {
			t.Errorf("Slug(%q, %q) = %q, want %q", tt.id, tt.name, got, tt.want)
		}
	}
}

func TestValidName_Names_Checked(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		ok   bool
	}{
		{"acme", true}, {"team-2", true}, {"", false}, {"Acme", false}, {"2fast", false},
		{"a.b", false}, {"a_b", false}, {"abcdefghijklmnopqrstuvwxyzabcdefg", false},
	}
	for _, tt := range tests {
		if got := ValidName(tt.name); got != tt.ok {
			t.Errorf("ValidName(%q) = %v, want %v", tt.name, got, tt.ok)
		}
	}
}

func TestBind_Members_RefCountedAndPersisted(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st, err := Open(dir, acme)
	if err != nil {
		t.Fatal(err)
	}
	k := Key{Team: "acme", Project: "demo", Service: "db"}
	srvA, mA, err := st.Bind(k, "aaaaaaaaaaaa", "aaaaaaaaaaaa.demo", "app", "postgres")
	if err != nil {
		t.Fatal(err)
	}
	srvB, mB, _ := st.Bind(k, "bbbbbbbbbbbb", "bbbbbbbbbbbb.demo", "ignored", "ignored")
	if srvA.Superuser == "" || srvA.Superuser != srvB.Superuser || srvB.Database != "app" || srvB.User != "postgres" {
		t.Errorf("the second member should get the same server: %+v vs %+v", srvA, srvB)
	}
	if mA.Password == "" || mA.Password == mB.Password || mA.Password == srvA.Superuser {
		t.Error("each member needs a password of their own, not the superuser's")
	}
	_, mA2, _ := st.Bind(k, "aaaaaaaaaaaa", "aaaaaaaaaaaa.demo", "app", "postgres")
	if mA2 != mA {
		t.Error("binding again changed the member's password")
	}
	if got := st.Users(k); len(got) != 2 {
		t.Errorf("users = %v, want 2", got)
	}

	reopened, err := Open(dir, acme)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := reopened.Bound("bbbbbbbbbbbb.demo", "db"); !ok || got.Key != k {
		t.Errorf("binding not persisted: %+v %v", got, ok)
	}
	steps := []struct {
		name     string
		scoped   string
		wantOK   bool
		wantLeft int
	}{
		{"first member", "aaaaaaaaaaaa.demo", true, 1},
		{"first member again", "aaaaaaaaaaaa.demo", false, 0},
		{"last member", "bbbbbbbbbbbb.demo", true, 0},
	}
	for _, s := range steps {
		_, left, ok, err := reopened.Unbind(s.scoped, "db")
		if err != nil || ok != s.wantOK || left != s.wantLeft {
			t.Errorf("%s: Unbind(%s) = %d, %v, %v; want %d, %v", s.name, s.scoped, left, ok, err, s.wantLeft, s.wantOK)
		}
	}
	if bs := reopened.BoundServices("aaaaaaaaaaaa.demo"); len(bs) != 0 {
		t.Errorf("bound after unbinding: %v", bs)
	}
}
