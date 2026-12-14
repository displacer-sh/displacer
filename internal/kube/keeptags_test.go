package kube

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/remote"
)

// tagsOf is repo's tags, less released ones. The test registry keeps a
// tag whose manifest was deleted; real ones drop it with the manifest.
func tagsOf(t *testing.T, repo string) []string {
	t.Helper()
	r, _ := name.NewRepository(repo)
	tags, err := remote.List(r)
	if err != nil {
		t.Fatal(err)
	}
	hold, _ := placeholder()
	var out []string
	for _, tag := range tags {
		if d, err := remote.Head(r.Tag(tag)); err == nil && d.Digest.String() != hold {
			out = append(out, tag)
		}
	}
	slices.Sort(out)
	return out
}

func TestEngine_PruneTeam_KeepTags_EachClusterReleasesItsOwn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	prefix := teamRegistry(t, false)
	push := map[string]string{prefix: ""}
	dir := t.TempDir()
	cluster := func(id string) *Engine {
		e, _ := newTest()
		e.build = buildOptionsOf(Options{BuildKit: "tcp://x"})
		e.replaced.path = filepath.Join(dir, id+".json")
		e.cluster = id
		return e
	}
	a, b := cluster("aaa"), cluster("bbb")
	repo := prefix + "/displacer/o1/displacer-demo-api"
	old, _ := replace(t, a, prefix, "o1/displacer-demo-api:dev")
	runs := map[string]map[string]bool{repo: {old.String(): true}}

	// An unnamed keep tag from an older agent.
	ref, _ := name.ParseReference(repo + "@" + old.String())
	desc, _ := remote.Get(ref)
	legacy, _ := name.ParseReference(repo + ":" + keepPrefix + shortDigest(old.String()))
	if err := remote.Tag(legacy.(name.Tag), desc); err != nil {
		t.Fatal(err)
	}

	for _, e := range []*Engine{a, b} {
		if err := e.pruneTeam(ctx, runs, push); err != nil {
			t.Fatal(err)
		}
	}
	short := shortDigest(old.String())
	if got, want := tagsOf(t, repo), []string{"dev", "keep-aaa-" + short, "keep-bbb-" + short}; !slices.Equal(got, want) {
		t.Fatalf("tags = %v, want %v", got, want)
	}

	// a no longer runs it: only a's tag goes, and b's still holds it.
	age(a, teamGrace+time.Minute)
	if err := a.pruneTeam(ctx, nil, push); err != nil {
		t.Fatal(err)
	}
	if got, want := tagsOf(t, repo), []string{"dev", "keep-bbb-" + short}; !slices.Equal(got, want) {
		t.Fatalf("after a let go: tags = %v, want %v", got, want)
	}
	if !exists(repo, old) {
		t.Fatal("deleted a build b still runs")
	}
	if len(a.replaced.kept) != 0 || len(a.replaced.builds) != 1 {
		t.Errorf("a's record: kept %v, builds %v", a.replaced.kept, a.replaced.builds)
	}

	// b lets go too: the build goes on a's next pass.
	if err := b.pruneTeam(ctx, nil, push); err != nil {
		t.Fatal(err)
	}
	if err := a.pruneTeam(ctx, nil, push); err != nil {
		t.Fatal(err)
	}
	if got := tagsOf(t, repo); !slices.Equal(got, []string{"dev"}) {
		t.Errorf("tags = %v, want just dev", got)
	}
	if exists(repo, old) {
		t.Error("a build no cluster runs is still there")
	}
}

func TestEngine_ReleaseKeeps_RegistryRefusesDeletes_LeavesPlaceholderOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	prefix := teamRegistry(t, true)
	push := map[string]string{prefix: ""}
	e, _ := newTest()
	e.build = buildOptionsOf(Options{BuildKit: "tcp://x"})
	e.replaced.path = filepath.Join(t.TempDir(), "r.json")
	e.cluster = "aaa"
	repo := prefix + "/displacer/o1/displacer-demo-api"
	old, _ := replace(t, e, prefix, "o1/displacer-demo-api:dev")
	if err := e.pruneTeam(ctx, map[string]map[string]bool{repo: {old.String(): true}}, push); err != nil {
		t.Fatal(err)
	}
	e.replaced.builds = nil // only the keep tag is under test

	if err := e.releaseKeeps(ctx, nil, push); err == nil {
		t.Fatal("no word that the registry refuses deletes")
	}
	hold, _ := placeholder()
	if d, _ := tagDigest(ctx, target{push: prefix}, repo, "keep-aaa-"+shortDigest(old.String())); d != hold {
		t.Fatalf("keep tag points at %s, want the placeholder", d)
	}
	if err := e.releaseKeeps(ctx, nil, push); err != nil {
		t.Errorf("second pass: %v", err)
	}
	if _, kept, _ := heldBy(ctx, target{push: prefix}, repo, old.String()); kept {
		t.Error("the released build still counts as held")
	}
}
