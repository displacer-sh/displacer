package daemon

import (
	"fmt"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"displacer.sh/displacer/internal/controller"
)

// A CodingAgent is a coding agent (Claude Code, Codex, Cursor…) connected
// to displacer's MCP server. Each `displacer mcp` process attaches for as
// long as its client keeps the session open (handleCodingAttach), saying
// who the client is, as the client named itself at initialize, and the
// directory it works in. Not to be confused with displacer's own agents,
// the servers in Info.Agents.
type CodingAgent struct {
	ID      int       `json:"id"`
	Client  string    `json:"client"`            // the MCP client's name: "claude-code", "codex-mcp-client"…
	Title   string    `json:"title,omitempty"`   // its display name, if it sent one
	Version string    `json:"version,omitempty"` // the client's version
	Dir     string    `json:"dir"`               // where the MCP server was started
	PID     int       `json:"pid,omitempty"`     // the `displacer mcp` process
	Since   time.Time `json:"since"`
	// Instance is the running instance whose directory holds Dir, as
	// ProjectFor finds it; "" if none does.
	Instance string `json:"instance,omitempty"`
	// Name and Mark name the client for people and say which mark it
	// shows (internal/marks), filled in when Info is served.
	Name string `json:"name,omitempty"`
	Mark string `json:"mark,omitempty"`
	// Doing is what its last call through displacer says it is at, in a
	// few words ("editing api"); "" until it asks for something.
	Doing string `json:"doing,omitempty"`
}

// codingBook holds the attached coding agents. It has its own lock: Info
// reads it while holding none.
type codingBook struct {
	mu   sync.Mutex
	next int
	m    map[int]CodingAgent
}

// add lists a, giving it the next ID and the time it attached.
func (b *codingBook) add(a CodingAgent) CodingAgent {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.m == nil {
		b.m = map[int]CodingAgent{}
	}
	b.next++
	a.ID, a.Since = b.next, time.Now()
	b.m[a.ID] = a
	return a
}

func (b *codingBook) remove(id int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.m, id)
}

func (b *codingBook) list() []CodingAgent {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]CodingAgent, 0, len(b.m))
	for _, a := range b.m {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// handleCodingAttach keeps a coding agent listed while the request is open:
// the MCP server holds it for its session, so a client that quits, crashes
// or is killed drops off when the socket closes, with nothing to time out.
func (d *Daemon) handleCodingAttach(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	a := CodingAgent{Client: q.Get("client"), Title: q.Get("title"), Version: q.Get("version"), Dir: q.Get("dir")}
	_, _ = fmt.Sscan(q.Get("pid"), &a.PID)
	if a.Client == "" {
		http.Error(w, "client is required", http.StatusBadRequest)
		return
	}
	a = d.coding.add(a)
	defer d.coding.remove(a.ID)
	inst := ProjectFor(a.Dir, d.Info().Projects)
	on := controller.Event{Project: inst, Kind: controller.KindCoding, Agent: a.label(), Outcome: controller.OutcomeStarted}
	d.noteAbout(on, "coding agent %s connected", a.label())
	defer func() {
		on.Outcome = controller.OutcomeDone
		d.noteAbout(on, "coding agent %s disconnected", a.label())
	}()
	w.Header().Set(codingIDHeader, strconv.Itoa(a.ID))
	w.WriteHeader(http.StatusOK)
	if f, ok := w.(http.Flusher); ok {
		f.Flush() // the client waits for this before it counts as attached
	}
	select {
	case <-r.Context().Done():
	case <-d.ctx.Done():
	}
}

// label is the name the agent shows in events: its title, or its client.
func (a CodingAgent) label() string {
	if a.Title != "" {
		return a.Title
	}
	return a.Client
}

// codingAgents is the attached coding agents, each with its instance.
func (d *Daemon) codingAgents(projects []ProjectInfo) []CodingAgent {
	as := d.coding.list()
	for i := range as {
		as[i].Instance = ProjectFor(as[i].Dir, projects)
	}
	return as
}

// ProjectFor is the running instance that contains dir: the deepest
// instance directory that is dir or one of its parents, or "".
func ProjectFor(dir string, projects []ProjectInfo) string {
	if dir == "" {
		return ""
	}
	dir, _ = filepath.Abs(dir)
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		dir = r
	}
	best, bestLen := "", -1
	for _, p := range projects {
		pd := p.Dir
		if r, err := filepath.EvalSymlinks(pd); err == nil {
			pd = r
		}
		if (dir == pd || strings.HasPrefix(dir, pd+string(filepath.Separator))) && len(pd) > bestLen {
			best, bestLen = p.Name, len(pd)
		}
	}
	return best
}
