package wire

import (
	"slices"
	"strings"
)

// Added with sweeping gone worktrees' builds: an older agent answers
// "unknown method", and keeps them.
const MForgetBuilds = "forgetBuilds" // ForgetBuilds -> ForgotBuilds

// ForgetBuilds asks a node to delete the caller's builds of a project's
// instances that are gone (a removed worktree's). Tags are as the
// controller names them (controller.ImageTag), before a node scopes them
// to their owner. A build counts as the project's when its tag starts
// with Prefix, ends with "-<service>:dev" for one of Services, and isn't
// Live or under one of Others (another project whose name starts with
// this one's). The node keeps anything a workload runs.
type ForgetBuilds struct {
	Prefix   string   `json:"prefix"`
	Services []string `json:"services"`
	Live     []string `json:"live"`
	Others   []string `json:"others,omitempty"`
}

// ForgotBuilds is the tags a node deleted.
type ForgotBuilds struct {
	Removed []string `json:"removed,omitempty"`
}

// Matches reports whether tag, as the controller names it, is one of p's
// gone builds.
func (p ForgetBuilds) Matches(tag string) bool {
	rest, ok := strings.CutPrefix(tag, p.Prefix)
	if !ok || rest == "" || slices.Contains(p.Live, tag) {
		return false
	}
	for _, o := range p.Others {
		if strings.HasPrefix(tag, o) {
			return false
		}
	}
	for _, s := range p.Services {
		if inst, ok := strings.CutSuffix(rest, "-"+s+":dev"); ok && inst != "" {
			return true
		}
	}
	return false
}
