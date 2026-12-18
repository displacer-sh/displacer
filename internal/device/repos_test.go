package device

import (
	"strings"
	"testing"
)

// TestSetRepo_MinBuild_RefusedUntilEveryoneReadsIt checks that an admin
// can sign a repo record only once the team's minimum build reads it, and
// then sets, lists and removes it.
func TestSetRepo_MinBuild_RefusedUntilEveryoneReadsIt(t *testing.T) {
	t.Parallel()
	d := soloDevice(t, nil)
	ctx := t.Context()
	d.o.Build = "0.4.0"

	if err := d.SetRepo(ctx, "acme/api", "main", nil); err == nil || !strings.Contains(err.Error(), "min-build 0.4.0") {
		t.Fatalf("SetRepo with no minimum build = %v, want a refusal naming the fix", err)
	}
	if err := d.SetMinBuild(ctx, "0.4.0"); err != nil {
		t.Fatal(err)
	}
	if err := d.SetRepo(ctx, "evil.example/acme/api", "main", nil); err == nil {
		t.Fatal("SetRepo took a name with a host in it")
	}
	if err := d.SetRepo(ctx, "acme/api", "main", []string{"base", "ci"}); err != nil {
		t.Fatalf("SetRepo = %v", err)
	}
	repos, err := d.Repos()
	if err != nil || len(repos) != 1 || repos[0].Branch != "main" || len(repos[0].MachineTags) != 2 {
		t.Fatalf("Repos = %+v, %v", repos, err)
	}
	if err := d.RemoveRepo(ctx, "ACME/api"); err != nil {
		t.Fatalf("RemoveRepo = %v", err)
	}
	if repos, _ := d.Repos(); len(repos) != 0 {
		t.Fatalf("after RemoveRepo, Repos = %+v", repos)
	}
}
