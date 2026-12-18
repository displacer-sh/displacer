package machine

import (
	"errors"
	"testing"

	"displacer.sh/displacer/internal/trust"
)

// TestRepos_SignedRecords_ListsThisMachines checks that a machine keeps
// the repos whose tags match its own, and none once it's removed.
func TestRepos_SignedRecords_ListsThisMachines(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	s, _ := enrolled(t, f, "base")
	recs := []trust.Record{
		f.add(f.admin, trust.KindRepoSet, trust.RepoSetBody{Repo: "acme/api", Branch: "main", MachineTags: []string{"base"}}),
		f.add(f.admin, trust.KindRepoSet, trust.RepoSetBody{Repo: "acme/gpu", Branch: "main", MachineTags: []string{"gpu"}}),
		f.add(f.admin, trust.KindRepoSet, trust.RepoSetBody{Repo: "acme/all", Branch: "trunk"}),
	}
	if _, err := s.m.log.Add(recs); err != nil {
		t.Fatal(err)
	}
	got := s.m.Repos()
	if len(got) != 2 || got[0].Repo != "acme/all" || got[1].Repo != "acme/api" {
		t.Fatalf("Repos = %+v; want acme/all and acme/api", got)
	}
	if _, err := s.m.log.Add([]trust.Record{f.add(f.admin, trust.KindMachineRemove, trust.MachineRemoveBody{Name: "devbox"})}); err != nil {
		t.Fatal(err)
	}
	if got := s.m.Repos(); len(got) != 0 {
		t.Fatalf("a removed machine's Repos = %+v; want none", got)
	}
}

// TestGitHubApp_SealedEnv_OpensOnlyForTheAgent checks that a machine opens
// the team's GitHub App only when it's sealed to it, and never hands it to
// a container, whoever asks.
func TestGitHubApp_SealedEnv_OpensOnlyForTheAgent(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	s := enrolledAs(t, f, "devbox")
	other := enrolledAs(t, f, "other")
	if _, err := s.m.GitHubApp(t.Context()); !errors.Is(err, ErrNoGitHubApp) {
		t.Fatalf("GitHubApp with none sealed = %v, want ErrNoGitHubApp", err)
	}
	e, _ := f.sealEnv(trust.GitHubAppEnv, 1, map[string]string{"GITHUB_APP_PRIVATE_KEY": "pem"}, s.m.Key(), f.admin.Public())
	for _, srv := range []*server{s, other} {
		if _, err := srv.m.Log().Add(f.recs); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.m.takeEnvelope(wireEnvelope(t, e)); err != nil {
		t.Fatal(err)
	}
	vals, err := s.m.GitHubApp(t.Context())
	if err != nil || vals["GITHUB_APP_PRIVATE_KEY"] != "pem" {
		t.Fatalf("GitHubApp = %v, %v", vals, err)
	}
	if _, err := other.m.GitHubApp(t.Context()); !errors.Is(err, ErrNoGitHubApp) {
		t.Fatalf("a machine it isn't sealed to = %v, want ErrNoGitHubApp", err)
	}
	if _, err := s.m.Secrets(t.Context(), f.member[:12], trust.GitHubAppEnv); err == nil {
		t.Fatal("a container got the team's GitHub App")
	}
}
