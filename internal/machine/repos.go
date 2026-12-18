package machine

import (
	"context"
	"errors"
	"slices"

	"displacer.sh/displacer/internal/trust"
)

// Repos lists the repos the team's signed records give this machine to
// keep checked out: each repo.set whose tags match this machine's, sorted
// by name. A machine that isn't a current member of a team keeps none.
func (m *Machine) Repos() []trust.Repo {
	var out []trust.Repo
	m.log.View(func(st *trust.State) {
		me, ok := m.self(st)
		if !ok {
			return
		}
		for _, r := range st.Repos() {
			if r.For(me.Tags) {
				out = append(out, r)
			}
		}
	})
	return out
}

// ErrNoGitHubApp means the team's GitHub App isn't sealed to this machine.
var ErrNoGitHubApp = errors.New("the team's GitHub App isn't sealed to this machine: " +
	"an admin runs `displacer team github create` with a tag this machine has")

// GitHubApp opens the team's GitHub App ([trust.GitHubAppEnv]) in memory,
// if it's sealed to this machine. Its values never leave the agent: they
// mint this machine's own tokens. Errors carry no values.
func (m *Machine) GitHubApp(ctx context.Context) (map[string]string, error) {
	sealedToMe := false
	m.log.View(func(st *trust.State) {
		me, ok := m.self(st)
		if !ok {
			return
		}
		env, ok := st.Env(trust.GitHubAppEnv)
		sealedToMe = ok && slices.Contains(env.Recipients, me.Key.ID())
	})
	if !sealedToMe {
		return nil, ErrNoGitHubApp
	}
	return m.open(ctx, trust.GitHubAppEnv)
}
