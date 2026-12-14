package demo

import (
	"context"
	"maps"
	"sync"
	"time"

	"displacer.sh/displacer/internal/agentsetup"
	"displacer.sh/displacer/internal/config"
	"displacer.sh/displacer/internal/daemon"
)

// Settings, the team's detail and the coding agents' setup as the app's
// handlers take them (daemon.Backend). The demo writes no real file: an
// edit to the settings or a project's agent files lives in this process's
// memory, so the page can be tried and a restart of ui-demo forgets it.

// memory is what Settings and the agents' setup changed in this process.
type memory struct {
	mu     sync.Mutex
	file   map[string]string // the env file, once read from the world
	set    map[string]bool   // projects whose agent files were set up here
	opened time.Time
}

// Settings is the world's settings with the edits made here. The demo's
// environment is its own, and it holds one setting.
func (b *Backend) Settings() daemon.SettingsState {
	cfg, file := config.Config{}, map[string]string{}
	if e, ok := b.World.(envSource); ok {
		cfg, file = e.WebEnv()
	}
	b.mem.mu.Lock()
	defer b.mem.mu.Unlock()
	if b.mem.file == nil {
		b.mem.file, b.mem.opened = file, time.Now().Add(-41*time.Hour)
	}
	in := b.Info()
	return daemon.SettingsState{Config: cfg, EnvFile: "~/.config/displacer/.env", File: maps.Clone(b.mem.file),
		InEnv: func(n string) bool { return n == "DISPLACER_LOG_LEVEL" },
		Facts: daemon.DaemonFacts{Version: "0.9.3", Commit: "a1b2c3d", Built: "2026-12-10T09:00:00Z", PID: in.PID, Started: b.mem.opened,
			Node: in.Node, Dir: cfg.Dir, Socket: cfg.SocketPath(), Log: cfg.DaemonLogPath(), Docker: cfg.Docker.Host,
			Router: cfg.Daemon.RouterListen}}
}

// WriteSettings keeps the change in memory. It reads the settings first,
// which loads the world's env file the first time.
func (b *Backend) WriteSettings(set map[string]string) error {
	b.Settings()
	b.mem.mu.Lock()
	defer b.mem.mu.Unlock()
	for k, v := range set {
		if v == "" {
			delete(b.mem.file, k)
		} else {
			b.mem.file[k] = v
		}
	}
	return nil
}

// TeamDetail is the world's team in full, when it has one.
func (b *Backend) TeamDetail(ctx context.Context) daemon.TeamDetail {
	if t, ok := b.World.(teamDetailSource); ok {
		return t.TeamDetail(ctx)
	}
	return daemon.TeamDetail{}
}

// AgentSetup is the world's, until a setup here.
func (b *Backend) AgentSetup(project string) (agentsetup.Status, bool) {
	b.mem.mu.Lock()
	done := b.mem.set[project]
	b.mem.mu.Unlock()
	if done {
		return agentsetup.Status{MCP: true, Hook: true, Notes: true}, true
	}
	if a, ok := b.World.(agentSetupSource); ok {
		return a.AgentSetup(project)
	}
	return agentsetup.Status{}, false
}

// SetUpAgents says which files it would write, and remembers it did.
func (b *Backend) SetUpAgents(project string) ([]agentsetup.Change, error) {
	st, ok := b.AgentSetup(project)
	if !ok {
		return nil, errDemo
	}
	ch := []agentsetup.Change{}
	if !st.MCP {
		ch = append(ch, agentsetup.Change{Path: ".mcp.json", What: "added the displacer MCP server"})
	}
	if !st.Hook {
		ch = append(ch, agentsetup.Change{Path: ".claude/settings.json", What: "added the SessionStart hook"})
	}
	if !st.Notes {
		ch = append(ch, agentsetup.Change{Path: "AGENTS.md", What: "added the displacer section"})
	}
	b.mem.mu.Lock()
	defer b.mem.mu.Unlock()
	if b.mem.set == nil {
		b.mem.set = map[string]bool{}
	}
	b.mem.set[project] = true
	return ch, nil
}
