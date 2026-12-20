package dockerengine

import (
	"maps"
	"strings"

	"displacer.sh/displacer/internal/engine"
)

// The labels Docker Compose puts on its containers. OrbStack and Docker
// Desktop group containers by the project label and show the service
// label inside the group, so displacer sets them too.
const (
	composeProject = "com.docker.compose.project"
	composeService = "com.docker.compose.service"
)

// grouped returns labels with the compose labels added, so a project's
// containers show as one group. The group is "displacer-<project>", never
// the project's own compose name: with that, `docker compose down` in the
// project's folder would treat displacer's containers as its own. A proxy
// is "<service>-proxy" in the group. labels without a project are
// returned as they are.
func grouped(labels map[string]string) map[string]string {
	project := labels[engine.LabelPrefix+"project"]
	if project == "" {
		return labels
	}
	out := maps.Clone(labels)
	out[composeProject] = "displacer-" + composeName(project)
	if s := labels[engine.LabelPrefix+"service"]; s != "" {
		if labels[engine.LabelPrefix+"role"] == "proxy" {
			s += "-proxy"
		}
		out[composeService] = s
	}
	return out
}

// composeName is name as a compose project name allows: lowercase
// letters, digits, dashes and underscores. An owner-scoped project on a
// shared machine ("<owner>.<project>") becomes "<owner>-<project>".
func composeName(name string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		case r >= 'A' && r <= 'Z':
			return r + ('a' - 'A')
		default:
			return '-'
		}
	}, name)
}
