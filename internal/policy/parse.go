package policy

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"
)

// Parse decodes a policy written as YAML and checks it with
// [Policy.Validate]. It's strict. Unknown fields, capabilities, roles and
// selector prefixes, empty grants, duplicate or unknown groups and group
// cycles are all errors that say where they are. Empty input is the zero
// policy, which denies everyone but owners and admins.
func Parse(b []byte) (Policy, error) {
	var p Policy
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&p); err != nil && !errors.Is(err, io.EOF) {
		return Policy{}, fmt.Errorf("policy: %w", err)
	}
	if err := p.Validate(); err != nil {
		return Policy{}, err
	}
	return p, nil
}

// Validate checks a policy however it was decoded, since records hold it
// as JSON. It reports the first problem found, naming a grant by its place
// in the list counted from 1.
func (p Policy) Validate() error {
	if err := p.validateGroups(); err != nil {
		return err
	}
	for i, g := range p.Grants {
		if err := p.validateGrant(g); err != nil {
			return fmt.Errorf("policy: grant %d: %w", i+1, err)
		}
	}
	return nil
}

// validateGroups checks group names and members, that every group a
// member names exists, and that no group contains itself.
func (p Policy) validateGroups() error {
	for _, name := range p.groupNames() {
		members := p.Groups[name]
		if name == "" || strings.Contains(name, ":") {
			return fmt.Errorf("policy: group %q: a group name is not empty and has no colon", name)
		}
		for _, m := range members {
			if m == "" {
				return fmt.Errorf("policy: group %s: empty member", name)
			}
			if ref, ok := strings.CutPrefix(m, prefixGroup); ok {
				if _, known := p.Groups[ref]; !known {
					return fmt.Errorf("policy: group %s: unknown group %q", name, ref)
				}
			}
		}
	}
	for _, name := range p.groupNames() {
		if cyc := p.cycleFrom(name, nil); cyc != nil {
			return fmt.Errorf("policy: group %s: groups contain each other: %s", name, strings.Join(cyc, " -> "))
		}
	}
	return nil
}

// groupNames is the group names, sorted, so errors come out the same
// every time.
func (p Policy) groupNames() []string {
	names := make([]string, 0, len(p.Groups))
	for n := range p.Groups {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// cycleFrom returns the path of a group cycle reachable from name, or nil.
func (p Policy) cycleFrom(name string, path []string) []string {
	for i, n := range path {
		if n == name {
			return append(path[i:], name)
		}
	}
	path = append(path, name)
	for _, m := range p.Groups[name] {
		if ref, ok := strings.CutPrefix(m, prefixGroup); ok {
			if cyc := p.cycleFrom(ref, path); cyc != nil {
				return cyc
			}
		}
	}
	return nil
}

// validateGrant checks one grant's selectors and capabilities, and refuses
// exec, deploy or host for role:viewer.
func (p Policy) validateGrant(g Grant) error {
	if len(g.Who) == 0 {
		return errors.New("who is empty")
	}
	if len(g.Machines) == 0 {
		return errors.New("machines is empty")
	}
	if len(g.Can) == 0 {
		return errors.New("can is empty")
	}
	viewer := false
	for _, w := range g.Who {
		if err := p.validateWho(w); err != nil {
			return fmt.Errorf("who: %w", err)
		}
		viewer = viewer || w == prefixRole+Viewer
	}
	for _, m := range g.Machines {
		if err := validateMachine(m); err != nil {
			return fmt.Errorf("machines: %w", err)
		}
	}
	for _, e := range g.Environments {
		if e == "" {
			return errors.New("environments: empty name")
		}
	}
	for _, c := range g.Can {
		if !isCapability(c) {
			return fmt.Errorf("can: unknown capability %q (want %s)", c, strings.Join(Capabilities(), ", "))
		}
		if viewer && viewerForbidden(c) {
			return fmt.Errorf("can: %s may never be granted to viewers", c)
		}
	}
	return nil
}

// validateWho checks one selector in a grant's Who.
func (p Policy) validateWho(w string) error {
	if w == Any {
		return nil
	}
	if r, ok := strings.CutPrefix(w, prefixRole); ok {
		if !isRole(r) {
			return fmt.Errorf("unknown role %q (want %s)", r, strings.Join(Roles(), ", "))
		}
		return nil
	}
	if g, ok := strings.CutPrefix(w, prefixGroup); ok {
		if _, known := p.Groups[g]; !known {
			return fmt.Errorf("unknown group %q", g)
		}
		return nil
	}
	if id, ok := strings.CutPrefix(w, prefixPerson); ok {
		if id == "" {
			return errors.New("person: needs an ID or identity")
		}
		return nil
	}
	return fmt.Errorf("unknown selector %q (want role:, group:, person: or *)", w)
}

// validateMachine checks one selector in a grant's Machines.
func validateMachine(m string) error {
	if m == Any {
		return nil
	}
	if t, ok := strings.CutPrefix(m, prefixTag); ok {
		if t == "" {
			return errors.New("tag: needs a tag")
		}
		return nil
	}
	if n, ok := strings.CutPrefix(m, prefixMachine); ok {
		if n == "" {
			return errors.New("machine: needs a name")
		}
		return nil
	}
	return fmt.Errorf("unknown selector %q (want tag:, machine: or *)", m)
}
