package node

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"displacer.sh/displacer/internal/wire"
)

// withSecrets is s's environment with its Environment's secrets filled
// in, or s.Env as it is when it names none. The package doc's
// "Environments" section gives the rules. Who may run with it was
// asked before (authorizeRPC); here it is only opened.
func (r *Runtime) withSecrets(ctx context.Context, s wire.ServiceSpec) ([]string, error) {
	if s.Environment == "" {
		return s.Env, nil
	}
	if r.opts.Secrets == nil {
		return nil, fmt.Errorf("%s asks for environment %s, and this machine can't open environments", s.Service, s.Environment)
	}
	owner := r.owner(s.Project)
	if c, ok := callerOf(ctx); ok {
		owner = c.owner
	}
	secrets, err := r.opts.Secrets(ctx, owner, s.Environment)
	if err != nil {
		return nil, fmt.Errorf("%s: environment %s: %w", s.Service, s.Environment, err)
	}
	return fillEnv(s.Env, secrets), nil
}

// fillEnv is env with secrets set where env leaves them unset or empty.
// env itself is not changed: the caller's spec keeps no values.
func fillEnv(env []string, secrets map[string]string) []string {
	out := slices.Clone(env)
	seen := map[string]bool{}
	for i, kv := range out {
		k, v, _ := strings.Cut(kv, "=")
		seen[k] = true
		if sv, ok := secrets[k]; ok && v == "" {
			out[i] = k + "=" + sv
		}
	}
	keys := make([]string, 0, len(secrets))
	for k := range secrets {
		if !seen[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		out = append(out, k+"="+secrets[k])
	}
	return out
}
