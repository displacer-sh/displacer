package controller

// HomeCost is what bringing an instance to this machine would add here:
// the services now on other nodes that would come home, and the memory
// their limits add up to. It's an estimate: a service that names no
// limit counts as a container with no figure, in Unlimited.
type HomeCost struct {
	Instance string `json:"instance"`
	// Services is the services that would come here, in name order.
	Services []string `json:"services,omitempty"`
	// Memory is the sum of those services' memory limits, in bytes.
	Memory int64 `json:"memory"`
	// Unlimited is how many of them name no memory limit.
	Unlimited int `json:"unlimited,omitempty"`
}

// HomeCost is what Home would bring here now. An overlay counts only its
// forks: the rest are its base's.
func (c *Controller) HomeCost() HomeCost {
	here := c.localName()
	out := HomeCost{Instance: c.id}
	c.mu.RLock()
	defer c.mu.RUnlock()
	team := !c.IsOverlay() && c.team.Info.Team != ""
	for _, svc := range c.proj.SortedNames() {
		if c.IsOverlay() && !c.forks[svc] {
			continue
		}
		if c.placement[svc] == here && (!team || !c.teamSvcs[svc]) {
			continue
		}
		out.Services = append(out.Services, svc)
		if s := c.proj.Services[svc]; s != nil && s.Memory > 0 {
			out.Memory += s.Memory
		} else {
			out.Unlimited++
		}
	}
	return out
}
