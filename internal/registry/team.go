package registry

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/google/go-containerregistry/pkg/authn"
)

// A team's registry logins are team environments whose names start with
// EnvPrefix. Each holds one login: REGISTRY (the host, or a host and path
// prefix it is for: "ghcr.io/acme"), USERNAME and PASSWORD (a password or
// token), sealed to the machines that pull with it like any environment.
// Using one is running in that environment as far as the team's policy
// goes: owners and admins may, others where a grant names it.
const EnvPrefix = "registry."

// The keys a registry environment holds.
const (
	KeyRegistry = "REGISTRY"
	KeyUsername = "USERNAME"
	KeyPassword = "PASSWORD"
	// KeyPush is "true" on the login builds push to (BuildTarget).
	KeyPush = "PUSH"
)

// IsEnv reports whether an environment name is a registry login's.
func IsEnv(env string) bool { return strings.HasPrefix(env, EnvPrefix) && len(env) > len(EnvPrefix) }

// TeamLogin is one registry environment, opened.
type TeamLogin struct {
	// Env is the environment's name.
	Env string
	// Prefix is what the login is for, from its REGISTRY value.
	Prefix string
	Login  Login
	// Push means builds on a cluster go under Prefix/displacer/ with this
	// login.
	Push bool
}

// FromEnv reads a registry environment's values. Errors name keys, never
// values.
func FromEnv(env string, values map[string]string) (TeamLogin, error) {
	prefix := strings.TrimSuffix(strings.TrimSpace(values[KeyRegistry]), "/")
	switch {
	case !IsEnv(env):
		return TeamLogin{}, fmt.Errorf("not a registry environment: its name must start with %q", EnvPrefix)
	case prefix == "":
		return TeamLogin{}, errors.New(env + " has no " + KeyRegistry + " (the host, or host/path prefix, it logs in to)")
	case values[KeyUsername] == "" || values[KeyPassword] == "":
		return TeamLogin{}, errors.New(env + " needs both " + KeyUsername + " and " + KeyPassword)
	}
	return TeamLogin{Env: env, Prefix: prefix, Login: Login{
		Source: "environment " + env,
		Scope:  "env:" + env,
		Auth:   authn.AuthConfig{Username: values[KeyUsername], Password: values[KeyPassword]},
	}, Push: values[KeyPush] == "true"}, nil
}

// BuildDir is where builds pushed with prefix go: every repository under
// it is displacer's, named by owner.
func BuildDir(prefix string) string { return strings.TrimSuffix(prefix, "/") + "/displacer" }

// Pushers is the logins marked for builds, in a fixed order (by name), so
// a build and the workload that runs it pick the same one.
func Pushers(logins []TeamLogin) []TeamLogin {
	var out []TeamLogin
	for _, l := range logins {
		if l.Push {
			out = append(out, l)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Env < out[j].Env })
	return out
}

// Matching is the logins whose prefix covers ref, most specific first
// (the longest prefix), then by environment name.
func Matching(logins []TeamLogin, ref string) []TeamLogin {
	var out []TeamLogin
	for _, l := range logins {
		if Covers(l.Prefix, ref) {
			out = append(out, l)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if len(out[i].Prefix) != len(out[j].Prefix) {
			return len(out[i].Prefix) > len(out[j].Prefix)
		}
		return out[i].Env < out[j].Env
	})
	return out
}
