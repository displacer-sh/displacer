package daemon

import (
	"context"
	"sort"
	"sync"

	"displacer.sh/displacer/internal/instance"
	"displacer.sh/displacer/internal/statefile"
)

// registration is what survives a daemon restart.
type registration struct {
	File   string `json:"file"`
	Remote string `json:"remote,omitempty"`
}

// registryFile is projects.json. Format 1 was the bare list of projects;
// format 2 holds it under "projects" so the file can carry a version.
type registryFile struct {
	Projects []registration `json:"projects"`
}

// registryFormat is projects.json's format and how an older file is
// brought up to it.
var registryFormat = statefile.Format{Current: 2, Steps: []statefile.Step{statefile.Wrap("projects")}}

// restore brings back the instances that were up when the daemon last
// stopped: bases first, then their overlays.
func (d *Daemon) restore(ctx context.Context) {
	var bases, overlays []registration
	for _, r := range d.loadRegistry() {
		if id, _, err := instance.Resolve(r.File); err == nil && id.IsOverlay() {
			overlays = append(overlays, r)
		} else {
			bases = append(bases, r)
		}
	}
	for _, group := range [][]registration{bases, overlays} {
		var wg sync.WaitGroup
		for _, r := range group {
			wg.Add(1)
			go func(r registration) {
				defer wg.Done()
				if _, err := d.start(ctx, r.File, r.Remote); err != nil {
					d.note("restore %s: %v", r.File, err)
					d.wait(r, err)
				}
			}(r)
		}
		wg.Wait()
	}
}

// loadRegistry reads projects.json; an unreadable one is logged and
// restores nothing.
func (d *Daemon) loadRegistry() []registration {
	var f registryFile
	if _, err := registryFormat.Load(d.cfg.RegistryPath(), &f); err != nil {
		d.log.Error("read project list", "path", d.cfg.RegistryPath(), "err", err)
	}
	return f.Projects
}

// saveRegistry records the projects that are up, so a restarted daemon
// brings them back, and those whose compose file doesn't load now
// (unloadable), so they aren't forgotten.
func (d *Daemon) saveRegistry() {
	d.mu.Lock()
	rs := []registration{}
	have := map[string]bool{}
	for _, p := range d.projects {
		if p.state == "up" || p.state == "starting" || p.state == "waiting" {
			rs = append(rs, registration{File: p.file, Remote: p.remote})
			have[p.file] = true
		}
	}
	for f, r := range d.unloadable {
		if !have[f] {
			rs = append(rs, r)
		}
	}
	d.mu.Unlock()
	sort.Slice(rs, func(i, j int) bool { return rs[i].File < rs[j].File })
	if err := registryFormat.Save(d.cfg.RegistryPath(), registryFile{Projects: rs}, 0o600); err != nil {
		d.log.Error("save project list", "path", d.cfg.RegistryPath(), "err", err)
	}
}
