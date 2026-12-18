package cli

import (
	"context"
	"path/filepath"
	"time"

	"displacer.sh/displacer/internal/gitcheckout"
	"displacer.sh/displacer/internal/machine"
)

// agentCheckouts makes an agent's checkout manager, or nil when this build
// can't mint tokens ([Extension.RepoTokens]). What it fetches comes from the
// team's signed repo records, and its tokens from the team's own GitHub
// App, sealed to this machine and opened here. The hub plays no part.
func agentCheckouts(e *env, o agentOpts, mach *machine.Machine) *gitcheckout.Manager {
	if e.ext.RepoTokens == nil {
		return nil
	}
	tokens := e.ext.RepoTokens(&Host{e: e}, mach.GitHubApp)
	src := gitcheckout.Pinned{Tokens: tokens, Pins: machinePins(mach)}
	return gitcheckout.New(gitcheckout.Options{Dir: filepath.Join(o.stateDir, "repos"), Source: src,
		Poll: e.cfg.Agent.RepoPoll, Retry: time.Minute, Protocols: e.cfg.Agent.GitProtocols, Log: e.log})
}

// machinePins lists the repos the team's log gives this machine.
func machinePins(mach *machine.Machine) func() ([]gitcheckout.Pin, error) {
	return func() ([]gitcheckout.Pin, error) {
		var out []gitcheckout.Pin
		for _, r := range mach.Repos() {
			out = append(out, gitcheckout.Pin{Repo: r.Repo, Branch: r.Branch})
		}
		return out, nil
	}
}

// AppValues opens the team's GitHub App on this machine, as
// [Extension.RepoTokens] is given it. It fails while the App isn't sealed
// to this machine, so a build mints nothing until an admin has made one.
type AppValues func(ctx context.Context) (map[string]string, error)
