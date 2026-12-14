package machine

import (
	"context"
	"errors"
	"slices"

	"displacer.sh/displacer/internal/registry"
	"displacer.sh/displacer/internal/trust"
)

// TeamLogins is node.Options.TeamLogins: the team's registry environments
// sealed to this machine, opened in memory. Which person may pull with
// which is the node's question, asked of the policy per pull. One that
// can't be opened or read is skipped and reported; the others still
// serve. Errors carry no values.
func (m *Machine) TeamLogins(ctx context.Context) ([]registry.TeamLogin, error) {
	if m.Team() == "" {
		return nil, nil
	}
	var names []string
	m.log.View(func(st *trust.State) {
		me, ok := m.self(st)
		if !ok {
			return
		}
		for _, env := range st.Envs() {
			if registry.IsEnv(env.Name) && slices.Contains(env.Recipients, me.Key.ID()) {
				names = append(names, env.Name)
			}
		}
	})
	var out []registry.TeamLogin
	var errs []error
	for _, env := range names {
		vals, err := m.open(ctx, env)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		l, err := registry.FromEnv(env, vals)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		out = append(out, l)
	}
	return out, errors.Join(errs...)
}
