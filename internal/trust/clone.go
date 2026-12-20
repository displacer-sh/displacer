package trust

import (
	"maps"
	"slices"
)

// Clone returns a deep copy of s. Applying records to the copy leaves s
// alone, so a caller can try a record before applying it for real. Person
// holds no slices or maps, so people are copied by value.
func (s *State) Clone() *State {
	c := NewState()
	c.team, c.name, c.founding, c.root = s.team, s.name, s.founding, s.root.clone()
	c.started, c.seq, c.hash = s.started, s.seq, s.hash
	c.policy, c.minBuild = slices.Clone(s.policy), s.minBuild
	maps.Copy(c.people, s.people)
	maps.Copy(c.retired, s.retired)
	maps.Copy(c.retiredTLS, s.retiredTLS)
	maps.Copy(c.envMax, s.envMax)
	for k, v := range s.devices {
		c.devices[k] = v.clone()
	}
	for k, v := range s.machines {
		c.machines[k] = v.clone()
	}
	for k, v := range s.admins {
		c.admins[k] = v.clone()
	}
	for k, v := range s.control {
		c.control[k] = v.clone()
	}
	for k, v := range s.envs {
		c.envs[k] = v.clone()
	}
	for k, v := range s.repos {
		c.repos[k] = v.clone()
	}
	return c
}
