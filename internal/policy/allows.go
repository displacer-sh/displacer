package policy

import (
	"fmt"
	"slices"
	"strings"
)

// Allows reports whether s may do capability c on t. Everything not
// granted is denied, and so is any c that isn't a capability. Owners and
// admins may do everything else. Viewers may never exec, deploy or have
// host.
func (p Policy) Allows(s Subject, t Target, c string) bool {
	_, ok := p.decide(s, t, c)
	return ok
}

// Explain says in one sentence why Allows answers as it does: the grant
// that allowed it, or why nothing did. Grants are counted from 1.
func (p Policy) Explain(s Subject, t Target, c string) string {
	i, ok := p.decide(s, t, c)
	switch {
	case ok && i < 0:
		return fmt.Sprintf("Allowed: an %s may do everything.", s.Role)
	case ok:
		return fmt.Sprintf("Allowed by grant %d, which gives %s.", i+1, describeGrant(p.Grants[i]))
	case !isCapability(c):
		return fmt.Sprintf("Denied: %q is not a capability.", c)
	case s.Role == Viewer && c == Host:
		return "Denied: viewers may never have host."
	case s.Role == Viewer && viewerForbidden(c):
		return fmt.Sprintf("Denied: viewers may never %s.", c)
	case c == Host:
		return fmt.Sprintf("Denied: no grant gives %s host on %s.", describeSubject(s), describeMachine(t))
	default:
		return fmt.Sprintf("Denied: no grant gives %s %s on %s %s.",
			describeSubject(s), c, describeMachine(t), describeEnv(t.Env))
	}
}

// decide returns whether s may do c on t, and the index of the grant that
// allowed it (-1 when the role alone did, or nothing did).
func (p Policy) decide(s Subject, t Target, c string) (int, bool) {
	if !isCapability(c) {
		return -1, false
	}
	if s.Role == Owner || s.Role == Admin {
		return -1, true
	}
	if s.Role == Viewer && viewerForbidden(c) {
		return -1, false
	}
	for i, g := range p.Grants {
		if p.covers(g, s, t, c) {
			return i, true
		}
	}
	return -1, false
}

// Environments lists the environments s may run in on some machine,
// sorted. Running in an environment hands its secrets to the containers,
// so this is also the environments whose secrets s can read. It's ["*"]
// when s may run in every environment, as owners and admins always may.
func (p Policy) Environments(s Subject) []string {
	if s.Role == Owner || s.Role == Admin {
		return []string{Any}
	}
	var envs []string
	for _, g := range p.Grants {
		if !slices.Contains(g.Can, Run) || !p.matchesWho(g, s) {
			continue
		}
		if slices.Contains(g.Environments, Any) {
			return []string{Any}
		}
		envs = append(envs, g.Environments...)
	}
	slices.Sort(envs)
	return slices.Compact(envs)
}

// Gives reports whether some grant in p gives capability c.
func (p Policy) Gives(c string) bool {
	for _, g := range p.Grants {
		if slices.Contains(g.Can, c) {
			return true
		}
	}
	return false
}

// describeGrant renders g for Explain, as "who can on machines in envs".
func describeGrant(g Grant) string {
	envs := "with no environment"
	switch {
	case slices.Contains(g.Environments, Any):
		envs = "in any environment"
	case len(g.Environments) > 0:
		envs = "in " + strings.Join(g.Environments, ", ")
	}
	machines := "on " + strings.Join(g.Machines, ", ")
	if slices.Contains(g.Machines, Any) {
		machines = "on any machine"
	}
	who := strings.Join(g.Who, ", ")
	if slices.Contains(g.Who, Any) {
		who = "everyone"
	}
	return fmt.Sprintf("%s %s %s %s", who, strings.Join(g.Can, ", "), machines, envs)
}

// describeSubject names s for Explain by identity, else person ID, with
// its role.
func describeSubject(s Subject) string {
	name := s.Identity
	if name == "" {
		name = s.Person
	}
	if name == "" {
		name = "this person"
	}
	if s.Role != "" {
		return fmt.Sprintf("%s (%s)", name, s.Role)
	}
	return name
}

func describeMachine(t Target) string {
	if t.Machine == "" {
		return "this machine"
	}
	return "machine " + t.Machine
}

func describeEnv(env string) string {
	if env == "" {
		return "outside any environment"
	}
	return "in environment " + env
}
