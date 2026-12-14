package gitcheckout

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/compose-spec/compose-go/v2/cli"

	"displacer.sh/displacer/internal/statefile"
	"displacer.sh/displacer/internal/wire"
)

// State is a repo's checkout: commit SHA of Branch, checked out in Dir.
type State struct {
	// Repo is the repo's full name, "owner/name", as the Source spelled it.
	Repo string `json:"repo"`
	// Branch is the repo's default branch.
	Branch string `json:"branch"`
	// SHA is the commit checked out.
	SHA string `json:"sha"`
	// Dir is the checkout's work tree.
	Dir string `json:"dir"`
	// ComposeFiles are the compose file and its override, if any,
	// relative to Dir. It's empty when the repo has no compose file.
	ComposeFiles []string `json:"composeFiles,omitempty"`
	// UpdatedAt is when the Manager last recorded this state, in UTC.
	UpdatedAt time.Time `json:"updatedAt"`
}

// Options configure a Manager.
type Options struct {
	// Dir is where checkouts live, each in Dir/<owner>/<name> lowercased,
	// with checkouts.json beside them.
	Dir string
	// Source lists the repos and hands out their tokens.
	Source Source
	// Poll is how often Run checks every repo's branch. It must be
	// positive.
	Poll time.Duration
	// Retry is how soon Run asks again after Source.Repos failed. It must
	// be positive.
	Retry time.Duration
	// Protocols are the git transports allowed, colon separated, as
	// GIT_ALLOW_PROTOCOL takes them: "https", or "https:file" for local
	// tests. Empty means "https".
	Protocols string
	// Git is the git binary. Empty means "git" on PATH.
	Git string
	// OnUpdate, if set, is told each checkout that moved, and each one
	// found already on disk the first time it's checked after start. It's
	// called on the goroutine doing the update, with no lock held, and
	// should return quickly: updates wait for it.
	OnUpdate func(State)
	// Log gets the Manager's warnings. Nil means slog.Default.
	Log *slog.Logger
}

// Manager keeps the checkouts. [Manager.Run] drives it. Moved, Checkout
// and Checkouts are safe to call from any goroutine. Update and SyncAll
// change the checkouts on disk and are meant to run one at a time, as Run
// runs them: two at once on the same repo would run git in the same
// directory together.
type Manager struct {
	o     Options
	git   git
	moved chan wire.RepoHead

	mu     sync.Mutex
	states map[string]State // lowercased repo -> checkout
}

// New makes a Manager. It does nothing until [Manager.Run] starts it.
func New(o Options) *Manager {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Manager{o: o, git: git{bin: cmpStr(o.Git, "git"), protocols: cmpStr(o.Protocols, "https")},
		moved: make(chan wire.RepoHead, 64), states: map[string]State{}}
}

// Moved is told a repo's default branch moved, as the hub's MRepoMoved
// says. It queues an update for Run and never blocks. When 64 updates are
// already queued it drops this one, and the next poll catches up.
func (m *Manager) Moved(head wire.RepoHead) {
	select {
	case m.moved <- head:
	default:
		m.o.Log.Warn("checkout updates queued up; leaving this one to the poll", "repo", head.Repo)
	}
}

// Checkout returns a repo's checkout, if there is one. repo is matched
// ignoring case.
func (m *Manager) Checkout(repo string) (State, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.states[strings.ToLower(repo)]
	return s, ok
}

// Checkouts lists every checkout, sorted by repo.
func (m *Manager) Checkouts() []State {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]State, 0, len(m.states))
	for _, s := range m.states {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Repo < out[j].Repo })
	return out
}

// Run updates checkouts until ctx ends: every repo now and on each poll,
// and one repo when [Manager.Moved] says it moved. Updates run one at a
// time. Its caller owns the goroutine and should wait for Run to return.
func (m *Manager) Run(ctx context.Context) {
	next := time.NewTimer(0)
	defer next.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-next.C:
			wait := m.o.Poll
			if err := m.SyncAll(ctx); err != nil {
				m.o.Log.Warn("checkouts: couldn't ask the hub", "err", err)
				wait = m.o.Retry
			}
			next.Reset(wait)
		case head := <-m.moved:
			if err := m.Update(ctx, head.Repo, head.SHA); err != nil {
				m.o.Log.Warn("checkout update", "repo", head.Repo, "err", err)
			}
		}
	}
}

// SyncAll updates every repo the Source lists. It fails only if the
// Source can't list them. It logs a repo that fails to update and goes on
// to the next.
func (m *Manager) SyncAll(ctx context.Context) error {
	heads, err := m.o.Source.Repos(ctx)
	if err != nil {
		return err
	}
	for _, h := range heads {
		if err := m.Update(ctx, h.Repo, h.SHA); err != nil {
			m.o.Log.Warn("checkout update", "repo", h.Repo, "err", err)
		}
	}
	return nil
}

// Update brings a repo's checkout to its default branch's tip. hint is the
// SHA the Source announced, if any. The tip the remote reports wins, so a
// stale or replayed announcement can't move a checkout back.
//
// Update asks the Source for a fresh token and checks its answer, then
// asks the remote for the tip. It does nothing more if the checkout is
// already there. A checkout left on disk at the tip by an earlier run is
// recorded without fetching. Otherwise it fetches the tip one commit deep,
// checks it out and records it.
func (m *Manager) Update(ctx context.Context, repo, hint string) error {
	if !ValidRepo(repo) {
		return fmt.Errorf("%q isn't a repo", repo)
	}
	tok, err := m.o.Source.Token(ctx, repo)
	if err != nil {
		return err
	}
	if !ValidRepo(tok.Repo) || !strings.EqualFold(tok.Repo, repo) || !validBranch(tok.Branch) {
		return fmt.Errorf("the hub's answer for %s doesn't name it or a branch", repo)
	}
	dir := m.dirFor(repo)
	if err := os.MkdirAll(m.o.Dir, 0o755); err != nil {
		return err
	}
	tip, err := m.git.lsRemote(ctx, m.o.Dir, tok)
	if err != nil {
		return err
	}
	if hint != "" && hint != tip {
		m.o.Log.Info("announced head isn't the branch's tip; using the tip", "repo", repo, "announced", hint, "tip", tip)
	}
	if cur, ok := m.Checkout(repo); ok && cur.SHA == tip && cur.Branch == tok.Branch {
		return nil
	}
	if cur, _ := m.git.head(ctx, dir); cur == tip {
		return m.record(tok, dir, tip)
	}
	sha, err := m.git.fetch(ctx, dir, tok)
	if err != nil {
		return err
	}
	m.o.Log.Info("checked out", "repo", tok.Repo, "branch", tok.Branch, "sha", sha, "dir", dir)
	return m.record(tok, dir, sha)
}

// dirFor is where repo's checkout lives: Dir/<owner>/<name>, lowercased.
func (m *Manager) dirFor(repo string) string {
	owner, name, _ := strings.Cut(strings.ToLower(repo), "/")
	return filepath.Join(m.o.Dir, owner, name)
}

// checkoutsFile is checkouts.json. Format 1 was the bare list. Format 2
// holds it under "checkouts" so it can carry a version.
type checkoutsFile struct {
	Checkouts []State `json:"checkouts"`
}

// checkoutsFormat is checkouts.json's format version and how an older one
// is brought up to date.
var checkoutsFormat = statefile.Format{Current: 2, Steps: []statefile.Step{statefile.Wrap("checkouts")}}

// record keeps a checkout's state, in memory and in Dir/checkouts.json,
// then tells Options.OnUpdate.
func (m *Manager) record(tok wire.RepoToken, dir, sha string) error {
	s := State{Repo: tok.Repo, Branch: tok.Branch, SHA: sha, Dir: dir, ComposeFiles: composeFiles(dir),
		UpdatedAt: time.Now().UTC()}
	m.mu.Lock()
	m.states[strings.ToLower(tok.Repo)] = s
	all := make([]State, 0, len(m.states))
	for _, s := range m.states {
		all = append(all, s)
	}
	m.mu.Unlock()
	sort.Slice(all, func(i, j int) bool { return all[i].Repo < all[j].Repo })
	if err := checkoutsFormat.Save(filepath.Join(m.o.Dir, "checkouts.json"), checkoutsFile{Checkouts: all}, 0o644); err != nil {
		return err
	}
	if m.o.OnUpdate != nil {
		m.o.OnUpdate(s)
	}
	return nil
}

// composeFiles finds the compose file the way docker compose does: the
// first default name present, then its override if any. An override
// without a compose file doesn't count.
func composeFiles(dir string) []string {
	var out []string
	for _, names := range [][]string{cli.DefaultFileNames, cli.DefaultOverrideFileNames} {
		if i := slices.IndexFunc(names, func(n string) bool {
			fi, err := os.Stat(filepath.Join(dir, n))
			return err == nil && fi.Mode().IsRegular()
		}); i >= 0 {
			out = append(out, names[i])
		}
		if len(out) == 0 {
			break
		}
	}
	return out
}

// cmpStr returns s, or def if s is empty.
func cmpStr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
