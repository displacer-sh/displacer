package wire

import (
	"fmt"
	"strconv"
	"strings"
)

// Compose's restart policies, as ServiceSpec.Restart carries them. ""
// is RestartUnlessStopped, what a node does without one.
const (
	RestartNo            = "no"
	RestartAlways        = "always"
	RestartOnFailure     = "on-failure" // or "on-failure:N", at most N restarts
	RestartUnlessStopped = "unless-stopped"
)

// ParseRestart reads a compose restart policy: the policy's name, and for
// on-failure:N the most restarts (0 for no limit). "" is unless-stopped.
func ParseRestart(policy string) (name string, limit int, err error) {
	name, n, limited := strings.Cut(policy, ":")
	switch {
	case policy == "":
		return RestartUnlessStopped, 0, nil
	case name == RestartOnFailure && limited:
		m, err := strconv.Atoi(n)
		if err != nil || m < 0 {
			return "", 0, fmt.Errorf("restart %q: on-failure takes a number of restarts", policy)
		}
		return name, m, nil
	case limited:
	case name == RestartNo, name == RestartAlways, name == RestartOnFailure, name == RestartUnlessStopped:
		return name, 0, nil
	}
	return "", 0, fmt.Errorf("restart %q: use no, always, on-failure[:N] or unless-stopped", policy)
}

// RunsOnce reports whether policy leaves a container exited once it
// exits 0: no and on-failure. Such a service is done once it has, like a
// job.
func RunsOnce(policy string) bool {
	name, _, err := ParseRestart(policy)
	return err == nil && (name == RestartNo || name == RestartOnFailure)
}
