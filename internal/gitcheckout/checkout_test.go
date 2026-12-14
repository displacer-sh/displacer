package gitcheckout

import (
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/wire"
)

// origin is a bare repository standing in for GitHub, with a work tree
// that pushes to it.
type origin struct {
	t          *testing.T
	bare, work string
}

func newOrigin(t *testing.T) *origin {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	o := &origin{t: t, bare: filepath.Join(root, "api.git"), work: filepath.Join(root, "work")}
	o.git(root, "init", "-q", "--bare", "-b", "main", o.bare)
	o.git(root, "init", "-q", "-b", "main", o.work)
	o.commit("compose.yaml", "services: {web: {image: nginx}}\n")
	return o
}

func (o *origin) git(dir string, args ...string) string {
	o.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		o.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// commit adds a file on main and pushes it, returning the new SHA.
func (o *origin) commit(name, body string) string {
	if err := os.WriteFile(filepath.Join(o.work, name), []byte(body), 0o644); err != nil {
		o.t.Fatal(err)
	}
	o.git(o.work, "add", ".")
	o.git(o.work, "commit", "-q", "-m", name)
	o.git(o.work, "push", "-q", o.bare, "main")
	return o.git(o.work, "rev-parse", "HEAD")
}

// fakeHub is the Source: the hub, with its token step faked.
type fakeHub struct {
	repos []wire.RepoHead
	tok   wire.RepoToken
	err   error
	asked int
}

func (f *fakeHub) Repos(context.Context) ([]wire.RepoHead, error) { return f.repos, f.err }
func (f *fakeHub) Token(_ context.Context, repo string) (wire.RepoToken, error) {
	f.asked++
	return f.tok, f.err
}

func newManager(t *testing.T, src Source, protocols string) *Manager {
	return New(Options{Dir: filepath.Join(t.TempDir(), "repos"), Source: src, Protocols: protocols,
		Log: slog.New(slog.DiscardHandler)})
}

// The checkout follows pushes one commit deep, a replayed announcement of
// an old head doesn't move it back, and a new manager on the same
// directory finds it on disk.
func TestManager_Pushes_FollowsDefaultBranch(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	first := o.git(o.work, "rev-parse", "HEAD")
	hub := &fakeHub{repos: []wire.RepoHead{{Repo: "acme/api"}},
		tok: wire.RepoToken{Repo: "acme/api", Token: "ghs_secret", CloneURL: "file://" + o.bare, Branch: "main"}}
	m := newManager(t, hub, "https:file")
	ctx := t.Context()

	if err := m.SyncAll(ctx); err != nil {
		t.Fatal(err)
	}
	s, ok := m.Checkout("ACME/api")
	if !ok || s.SHA != first || s.Branch != "main" || !slices.Equal(s.ComposeFiles, []string{"compose.yaml"}) {
		t.Fatalf("first checkout %+v, %v", s, ok)
	}
	if _, err := os.Stat(filepath.Join(s.Dir, "compose.yaml")); err != nil {
		t.Fatal(err)
	}

	second := o.commit("compose.override.yaml", "services: {web: {ports: ['80']}}\n")
	if err := m.Update(ctx, "acme/api", second); err != nil {
		t.Fatal(err)
	}
	s, _ = m.Checkout("acme/api")
	if s.SHA != second || !slices.Equal(s.ComposeFiles, []string{"compose.yaml", "compose.override.yaml"}) {
		t.Fatalf("after a push %+v", s)
	}
	if n := o.git(s.Dir, "rev-list", "--count", "HEAD"); n != "1" {
		t.Fatalf("checkout has %s commits, want a shallow 1", n)
	}

	if err := m.Update(ctx, "acme/api", first); err != nil {
		t.Fatal(err)
	}
	if s, _ = m.Checkout("acme/api"); s.SHA != second {
		t.Fatalf("a stale announcement moved the checkout to %s", s.SHA)
	}

	again := New(Options{Dir: m.o.Dir, Source: hub, Protocols: "https:file", Log: slog.New(slog.DiscardHandler)})
	if err := again.Update(ctx, "acme/api", ""); err != nil {
		t.Fatal(err)
	}
	if s, _ := again.Checkout("acme/api"); s.SHA != second {
		t.Fatalf("restarted manager has %+v", s)
	}
	if b, err := os.ReadFile(filepath.Join(m.o.Dir, "checkouts.json")); err != nil || !strings.Contains(string(b), second) {
		t.Fatalf("checkouts.json: %s, %v", b, err)
	}
}

func TestManagerUpdate_BadInput_Refused(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	good := wire.RepoToken{Repo: "acme/api", Token: "ghs_secret", CloneURL: "file://" + o.bare, Branch: "main"}
	for _, tc := range []struct {
		name, repo, protocols string
		tok                   func(wire.RepoToken) wire.RepoToken
		hubErr                error
		errHas                string
	}{
		{name: "not a repo", repo: "acme", errHas: "isn't a repo"},
		{name: "hub refuses", repo: "acme/api", hubErr: errors.New("devbox may not fetch acme/api here"), errHas: "may not fetch"},
		{name: "hub answers for another repo", repo: "acme/api",
			tok: func(t wire.RepoToken) wire.RepoToken { t.Repo = "acme/other"; return t }, errHas: "doesn't name it"},
		{name: "branch that reads as an option", repo: "acme/api",
			tok: func(t wire.RepoToken) wire.RepoToken { t.Branch = "--upload-pack=touch /tmp/x"; return t }, errHas: "branch"},
		{name: "branch escaping refs/heads", repo: "acme/api",
			tok: func(t wire.RepoToken) wire.RepoToken { t.Branch = "../../config"; return t }, errHas: "branch"},
		{name: "file URLs off by default", repo: "acme/api", protocols: "https", errHas: "git ls-remote"},
		{name: "no such branch", repo: "acme/api",
			tok: func(t wire.RepoToken) wire.RepoToken { t.Branch = "trunk"; return t }, errHas: "no branch trunk"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tok := good
			if tc.tok != nil {
				tok = tc.tok(tok)
			}
			p := tc.protocols
			if p == "" {
				p = "https:file"
			}
			m := newManager(t, &fakeHub{tok: tok, err: tc.hubErr}, p)
			err := m.Update(t.Context(), tc.repo, "")
			if err == nil || !strings.Contains(err.Error(), tc.errHas) {
				t.Fatalf("Update = %v, want %q", err, tc.errHas)
			}
			if strings.Contains(err.Error(), "ghs_secret") {
				t.Fatalf("token in error: %v", err)
			}
			if _, ok := m.Checkout(tc.repo); ok {
				t.Fatal("a refused update left a checkout")
			}
		})
	}
}

func TestManagerSyncAll_UnchangedTip_OnUpdateOnce(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	hub := &fakeHub{repos: []wire.RepoHead{{Repo: "acme/api"}},
		tok: wire.RepoToken{Repo: "acme/api", CloneURL: "file://" + o.bare, Branch: "main"}}
	var told []State
	m := New(Options{Dir: filepath.Join(t.TempDir(), "repos"), Source: hub, Protocols: "https:file",
		OnUpdate: func(s State) { told = append(told, s) }, Log: slog.New(slog.DiscardHandler)})
	for range 2 {
		if err := m.SyncAll(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if len(told) != 1 || told[0].Repo != "acme/api" {
		t.Fatalf("OnUpdate told %+v, want acme/api once", told)
	}
	if all := m.Checkouts(); len(all) != 1 || all[0].SHA != told[0].SHA {
		t.Fatalf("Checkouts = %+v", all)
	}
	if hub.asked != 2 {
		t.Fatalf("asked for %d tokens, want a fresh one per sync", hub.asked)
	}
}

// TestGit_Token_InEnvironmentNotArguments runs a fake git that records
// how it was called.
func TestGit_Token_InEnvironmentNotArguments(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	rec := filepath.Join(dir, "calls")
	fake := filepath.Join(dir, "git")
	script := `#!/bin/sh
echo "ARGS $*" >> ` + rec + `
env | grep -E '^GIT_' | sed 's/^/ENV /' >> ` + rec + `
case " $* " in
  *" ls-remote "*) printf '%s\trefs/heads/main\n' 1111111111111111111111111111111111111111 ;;
  *" init "*) mkdir -p .git ;;
  *" rev-parse "*) echo 1111111111111111111111111111111111111111 ;;
esac
`
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	hub := &fakeHub{tok: wire.RepoToken{Repo: "acme/api", Token: "ghs_secret", Branch: "main",
		CloneURL: "https://github.example/acme/api.git"}}
	m := New(Options{Dir: filepath.Join(dir, "repos"), Source: hub, Git: fake, Log: slog.New(slog.DiscardHandler)})
	if err := m.Update(t.Context(), "acme/api", ""); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(rec)
	calls := string(b)
	basic := base64.StdEncoding.EncodeToString([]byte("x-access-token:ghs_secret"))
	for _, want := range []string{
		"ENV GIT_CONFIG_KEY_0=http.https://github.example/.extraHeader",
		"ENV GIT_CONFIG_VALUE_0=Authorization: Basic " + basic,
		"ENV GIT_ALLOW_PROTOCOL=https",
		"ENV GIT_TERMINAL_PROMPT=0",
		"ARGS -c credential.helper= -c core.hooksPath=/dev/null ls-remote -- https://github.example/acme/api.git refs/heads/main",
		"fetch --quiet --depth=1 --no-tags --force -- https://github.example/acme/api.git",
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("no %q in:\n%s", want, calls)
		}
	}
	for _, line := range strings.Split(calls, "\n") {
		if strings.HasPrefix(line, "ARGS") && strings.Contains(line, "ghs_secret") || strings.Contains(line, basic) && strings.HasPrefix(line, "ARGS") {
			t.Errorf("token in arguments: %s", line)
		}
	}
}

// No token goes over plain HTTP or to a file URL.
func TestSiteOf_CloneURLs_HTTPSSiteOnly(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"https://github.com/acme/api.git": "https://github.com/",
		"https://ghe.corp:8443/a/b.git":   "https://ghe.corp:8443/",
		"http://github.com/acme/api.git":  "",
		"file:///tmp/api.git":             "",
	} {
		if got, _ := siteOf(in); got != want {
			t.Errorf("siteOf(%q) = %q, want %q", in, got, want)
		}
	}
}
