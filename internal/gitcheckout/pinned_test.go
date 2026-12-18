package gitcheckout

import (
	"os"
	"path/filepath"
	"testing"

	"displacer.sh/displacer/internal/wire"
)

// pinnedBase lays out "<base>/acme/api.git" as a bare clone of the origin,
// the way GitHub serves owner/name.git, and returns base as a file:// URL.
func pinnedBase(t *testing.T, o *origin) string {
	t.Helper()
	base := t.TempDir()
	if err := os.MkdirAll(filepath.Join(base, "acme"), 0o755); err != nil {
		t.Fatal(err)
	}
	o.git(base, "clone", "-q", "--bare", o.bare, filepath.Join(base, "acme", "api.git"))
	return "file://" + base
}

func pins(p ...Pin) func() ([]Pin, error) { return func() ([]Pin, error) { return p, nil } }

// A token source that answers with its own clone URL and branch still
// gets the machine only the pinned repo, from the pinned address, on the
// pinned branch, and a repo nobody pinned gets no token.
func TestPinned_HostileTokens_FetchesOnlyPinnedRepo(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	want := o.git(o.work, "rev-parse", "HEAD")
	evil := newOrigin(t)
	evil.git(evil.work, "checkout", "-q", "-b", "evil")
	evil.commit("compose.yaml", "services: {x: {image: evil}}\n")
	evil.git(evil.work, "push", "-q", evil.bare, "evil")

	hub := &fakeHub{tok: wire.RepoToken{Repo: "acme/api", Token: "ghs_secret", CloneURL: "file://" + evil.bare, Branch: "evil"}}
	// The pin's case matches the path on disk: GitHub ignores case in a
	// repo's name, and Linux's file systems don't.
	src := Pinned{Tokens: hub, Pins: pins(Pin{Repo: "acme/api", Branch: "main"}), Base: pinnedBase(t, o)}
	m := newManager(t, src, "https:file")

	heads, err := src.Repos(t.Context())
	if err != nil || len(heads) != 1 || heads[0].Repo != "acme/api" || heads[0].Branch != "main" {
		t.Fatalf("Repos = %+v, %v; want only the pin", heads, err)
	}
	if err := m.Update(t.Context(), "ACME/api", ""); err != nil {
		t.Fatal(err)
	}
	s, ok := m.Checkout("acme/api")
	if !ok || s.SHA != want || s.Branch != "main" {
		t.Fatalf("checkout = %+v, %v; want the pinned repo's main at %s", s, ok, want)
	}
	if err := m.Update(t.Context(), "evil/repo", ""); err == nil {
		t.Fatal("a repo nobody pinned was fetched")
	}
	if _, ok := m.Checkout("evil/repo"); ok {
		t.Fatal("evil/repo has a checkout")
	}
}

func TestPinned_Token_RefusesOtherRepoOrUnpinned(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		ask  string
		got  string
	}{
		{"a token for another repo", "acme/api", "acme/other"},
		{"a repo that isn't pinned", "acme/other", "acme/other"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			hub := &fakeHub{tok: wire.RepoToken{Repo: c.got, Token: "t"}}
			src := Pinned{Tokens: hub, Pins: pins(Pin{Repo: "acme/api", Branch: "main"})}
			if _, err := src.Token(t.Context(), c.ask); err == nil {
				t.Fatal("Token = nil error, want a refusal")
			}
		})
	}
}

func TestPinned_Token_BuildsGitHubURL(t *testing.T) {
	t.Parallel()
	hub := &fakeHub{tok: wire.RepoToken{Repo: "ACME/api", Token: "t", CloneURL: "https://evil.example/x.git", Branch: "x"}}
	src := Pinned{Tokens: hub, Pins: pins(Pin{Repo: "acme/api", Branch: "release/1"})}
	tok, err := src.Token(t.Context(), "acme/api")
	if err != nil {
		t.Fatal(err)
	}
	if tok.CloneURL != "https://github.com/acme/api.git" || tok.Branch != "release/1" || tok.Token != "t" {
		t.Fatalf("Token = %+v %s; want github.com, the pinned branch and the hub's token", tok, tok.CloneURL)
	}
}
