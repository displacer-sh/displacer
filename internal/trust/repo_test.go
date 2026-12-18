package trust

import (
	"errors"
	"testing"
)

func TestApplyRepoSet_AdminSets_StateListsIt(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.apply(f.admin, KindRepoSet, RepoSetBody{Repo: "Acme/API", Branch: "main", MachineTags: []string{"base"}})
	f.apply(f.admin, KindRepoSet, RepoSetBody{Repo: "acme/web", Branch: "trunk"})
	r, ok := f.s.Repo("acme/api")
	if !ok || r.Repo != "Acme/API" || r.Branch != "main" {
		t.Fatalf("Repo(acme/api) = %+v, %v; want Acme/API on main", r, ok)
	}
	if got := f.s.Clone().Repos(); len(got) != 2 || got[0].Repo != "Acme/API" || got[1].Branch != "trunk" {
		t.Fatalf("Clone().Repos() = %+v", got)
	}
	f.apply(f.admin, KindRepoSet, RepoSetBody{Repo: "acme/api", Branch: "release"})
	if r, _ := f.s.Repo("ACME/api"); r.Branch != "release" || r.Repo != "acme/api" {
		t.Fatalf("after a second repo.set, Repo = %+v; want it replaced", r)
	}
	f.apply(f.admin, KindRepoRemove, RepoRemoveBody{Repo: "ACME/API"})
	if _, ok := f.s.Repo("acme/api"); ok {
		t.Fatal("removed repo is still listed")
	}
	if err := f.try(f.admin, KindRepoRemove, RepoRemoveBody{Repo: "acme/api"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("removing a repo twice = %v, want ErrInvalid", err)
	}
}

func TestRepoSetBody_Validate_RefusesUnsafeNames(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		body RepoSetBody
		ok   bool
	}{
		{"plain", RepoSetBody{Repo: "acme/api", Branch: "main"}, true},
		{"nested branch", RepoSetBody{Repo: "acme/api", Branch: "release/1.x", MachineTags: []string{"base"}}, true},
		{"a host in the name", RepoSetBody{Repo: "evil.example/acme/api", Branch: "main"}, false},
		{"a dot-dot repo", RepoSetBody{Repo: "acme/..", Branch: "main"}, false},
		{"no branch", RepoSetBody{Repo: "acme/api"}, false},
		{"an option for a branch", RepoSetBody{Repo: "acme/api", Branch: "-upload-pack=x"}, false},
		{"a branch escaping refs/heads", RepoSetBody{Repo: "acme/api", Branch: "a/../../x"}, false},
		{"a bad tag", RepoSetBody{Repo: "acme/api", Branch: "main", MachineTags: []string{"Has Space"}}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.body.Validate(); (err == nil) != c.ok {
				t.Fatalf("Validate = %v, want ok %v", err, c.ok)
			}
		})
	}
}

func TestRepoFor_Tags_SelectsMachines(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		repo  []string
		tags  []string
		wants bool
	}{
		{"no tags means every machine", nil, nil, true},
		{"a shared tag", []string{"base", "ci"}, []string{"gpu", "ci"}, true},
		{"no shared tag", []string{"base"}, []string{"gpu"}, false},
		{"an untagged machine", []string{"base"}, nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := (Repo{MachineTags: c.repo}).For(c.tags); got != c.wants {
				t.Fatalf("For = %v, want %v", got, c.wants)
			}
		})
	}
}
