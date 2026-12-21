package cli

import (
	"log/slog"
	"path/filepath"
	"slices"
	"sync"

	"displacer.sh/displacer/internal/statefile"
)

// maxNames is how many names an agent keeps of those it was reached by.
const maxNames = 3

// reachedNames are the host names laptops and team machines dialed this
// agent by, newest first (mesh.Config.ReachedAs), kept in reached-as.json
// in its state directory. The agent reports them first in its stats
// (wire.MachineStats.Reach): a name someone reached it by is the best
// guess at one that keeps working when its IP changes, and an agent in a
// VM, or behind its cloud's NAT, has no other way to learn it.
type reachedNames struct {
	path string
	log  *slog.Logger

	mu    sync.Mutex
	names []string
}

// namesFile is the agent's reached-as.json.
type namesFile struct {
	Names []string `json:"names"`
}

// openReachedNames reads dir's reached-as.json; a missing or unreadable
// file starts it empty.
func openReachedNames(dir string, log *slog.Logger) *reachedNames {
	r := &reachedNames{path: filepath.Join(dir, "reached-as.json"), log: log}
	var f namesFile
	if _, err := statefile.V1.Load(r.path, &f); err != nil {
		log.Warn("read the names this agent was reached by", "err", err)
	}
	r.names = f.Names
	return r
}

// add puts name first, dropping the oldest past maxNames, and saves the
// list when it changed.
func (r *reachedNames) add(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.names) > 0 && r.names[0] == name {
		return
	}
	names := append([]string{name}, slices.DeleteFunc(slices.Clone(r.names), func(n string) bool { return n == name })...)
	r.names = names[:min(len(names), maxNames)]
	if err := statefile.V1.Save(r.path, namesFile{Names: r.names}, 0o600); err != nil {
		r.log.Warn("save the names this agent was reached by", "err", err)
	}
}

// list is the names, newest first.
func (r *reachedNames) list() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.names)
}
