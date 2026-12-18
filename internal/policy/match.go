package policy

import (
	"slices"
	"strings"
)

// covers reports whether grant g covers subject s doing c on target t.
func (p Policy) covers(g Grant, s Subject, t Target, c string) bool {
	return slices.Contains(g.Can, c) &&
		p.matchesWho(g, s) &&
		matchesMachine(g, t) &&
		(c == Host || matchesEnv(g, t.Env))
}

// matchesWho reports whether any selector in g's Who matches s.
func (p Policy) matchesWho(g Grant, s Subject) bool {
	for _, w := range g.Who {
		if p.whoMatches(w, s) {
			return true
		}
	}
	return false
}

// whoMatches reports whether the one selector w matches s. A role selector
// never matches a subject with no role.
func (p Policy) whoMatches(w string, s Subject) bool {
	if w == Any {
		return true
	}
	if r, ok := strings.CutPrefix(w, prefixRole); ok {
		return s.Role != "" && r == s.Role
	}
	if g, ok := strings.CutPrefix(w, prefixGroup); ok {
		return p.inGroup(g, s, map[string]bool{})
	}
	if ref, ok := strings.CutPrefix(w, prefixPerson); ok {
		return isSubject(ref, s)
	}
	return false
}

// inGroup reports whether s is in group name, following nested groups.
// seen guards against cycles in a policy that skipped Validate.
func (p Policy) inGroup(name string, s Subject, seen map[string]bool) bool {
	if seen[name] {
		return false
	}
	seen[name] = true
	for _, m := range p.Groups[name] {
		if ref, ok := strings.CutPrefix(m, prefixGroup); ok {
			if p.inGroup(ref, s, seen) {
				return true
			}
			continue
		}
		if isSubject(m, s) {
			return true
		}
	}
	return false
}

// isSubject reports whether ref names s: its person ID exactly, or its
// identity ignoring case (emails and GitHub logins are case-insensitive).
func isSubject(ref string, s Subject) bool {
	if ref == "" {
		return false
	}
	return (s.Person != "" && ref == s.Person) ||
		(s.Identity != "" && strings.EqualFold(ref, s.Identity))
}

// matchesMachine reports whether any selector in g's Machines matches t.
// A machine: selector never matches a target with no machine name.
func matchesMachine(g Grant, t Target) bool {
	for _, m := range g.Machines {
		if m == Any {
			return true
		}
		if tag, ok := strings.CutPrefix(m, prefixTag); ok && slices.Contains(t.Tags, tag) {
			return true
		}
		if n, ok := strings.CutPrefix(m, prefixMachine); ok && t.Machine != "" && n == t.Machine {
			return true
		}
	}
	return false
}

// matchesEnv reports whether g covers environment env. "*" matches any
// environment and none, a name matches only itself, and an empty list
// matches only "no environment".
func matchesEnv(g Grant, env string) bool {
	if slices.Contains(g.Environments, Any) {
		return true
	}
	if env == "" {
		return len(g.Environments) == 0
	}
	return slices.Contains(g.Environments, env)
}
