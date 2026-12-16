package daemon

import (
	"context"
	"path/filepath"
	"slices"

	"displacer.sh/displacer/internal/statefile"
)

// A renamed machine. The node name is part of every container's and
// network's name and label here, and saved placements name it. A daemon
// that starts under a new name (DISPLACER_NODE changed, or the name saved
// at pairing) takes over what it made under the old one, instead of
// treating that as another machine's: it clears the old containers and
// networks (Docker can't relabel them), and its controllers read the old
// name as this machine wherever a placement names it, so each service
// starts again here, once, on the same named volumes. The team knows this
// machine by its certificate, not its name, so nothing there changes.

// maxFormer is how many former names the daemon remembers.
const maxFormer = 8

// nodeNames is nodename.json in the config directory: the name the daemon
// last ran as, and the names it ran as before, newest first.
type nodeNames struct {
	Name   string   `json:"name"`
	Former []string `json:"former,omitempty"`
}

// nodeNamesPath is nodename.json in the config directory dir.
func nodeNamesPath(dir string) string { return filepath.Join(dir, "nodename.json") }

// next is n once the daemon runs as cur, and the name it ran as until now
// when that was another one ("" on the first start or under the same
// name). The old name goes first among the former, and cur leaves them.
func (n nodeNames) next(cur string) (nodeNames, string) {
	out := nodeNames{Name: cur}
	var was string
	if n.Name != "" && n.Name != cur {
		was = n.Name
		out.Former = append(out.Former, was)
	}
	for _, f := range n.Former {
		if f != cur && !slices.Contains(out.Former, f) {
			out.Former = append(out.Former, f)
		}
	}
	if len(out.Former) > maxFormer {
		out.Former = out.Former[:maxFormer]
	}
	return out, was
}

// takeOverRename runs before any project starts. When the daemon last ran
// under another name it clears that name's containers and networks, then
// records the name it runs as now; one it couldn't clear is tried again
// at the next start. A former name that is now a team machine's is that
// machine's, not this one's. It sets d.former, the names placements may
// still use for this machine.
func (d *Daemon) takeOverRename(ctx context.Context) {
	path := nodeNamesPath(d.cfg.Dir)
	var saved nodeNames
	if _, err := statefile.V1.Load(path, &saved); err != nil {
		d.log.Warn("read node name", "path", path, "err", err)
		return // a newer displacer's file, or unreadable: change nothing
	}
	n, was := saved.next(d.nodeName)
	for _, f := range n.Former {
		if _, ok, _ := d.server(f); !ok {
			d.former = append(d.former, f)
		}
	}
	if was != "" {
		if _, ok, _ := d.server(was); ok {
			d.note("this machine was %s, and %s is a team machine now: its containers are left to it", was, was)
		} else {
			t, err := d.rt.TakeOver(ctx, was)
			if err != nil {
				d.note("this machine was %s and is %s now; clearing what it ran as %s: %v (tried again at the next start)", was, d.nodeName, was, err)
				return
			}
			d.note("this machine was %s and is %s now: %d containers of %d projects start again under the new name", was, d.nodeName, t.Containers, len(t.Projects))
		}
	}
	if was != "" || saved.Name == "" || !slices.Equal(saved.Former, n.Former) {
		if err := statefile.V1.Save(path, n, 0o600); err != nil {
			d.log.Warn("save node name", "path", path, "err", err)
		}
	}
}
