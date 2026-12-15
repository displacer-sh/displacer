package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"displacer.sh/displacer/internal/controller"
)

// A coding agent's MCP tool calls, as its `displacer mcp` session reports them
// under the ID /v1/coding/attach gave it (the Displacer-Coding-Id header). Each
// becomes an event on the agent's instance, so the event log keeps them
// and Activity shows a session's calls.

// codingIDHeader carries an attached agent's ID back to its session.
const codingIDHeader = "Displacer-Coding-Id"

// maxCallArgs bounds what of a call's arguments the log keeps.
const maxCallArgs = 8

// registerCodingCalls serves POST /v1/coding/{id}/call.
func (d *Daemon) registerCodingCalls(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/coding/{id}/call", d.handleCodingCall)
}

// handleCodingCall publishes one tool call of an attached agent as an
// event on the instance that holds the agent's directory, with its
// arguments and result cut short.
func (d *Daemon) handleCodingCall(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		writeJSON(w, nil, fmt.Errorf("coding agent id %q", r.PathValue("id")))
		return
	}
	var c controller.Call
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&c); err != nil {
		writeJSON(w, nil, err)
		return
	}
	a, ok := d.coding.get(id)
	if !ok {
		writeJSON(w, nil, fmt.Errorf("no coding agent %d", id))
		return
	}
	c.Agent = a.label()
	d.coding.noteDoing(id, doing(c))
	c.Args = boundArgs(c.Args)
	c.Result = firstLine(c.Result, 120)
	c.Error = firstLine(c.Error, 400)
	inst := ProjectFor(a.Dir, d.projectDirs())
	d.publish(controller.Event{Time: time.Now(), Project: inst, Message: callMessage(c), Call: &c,
		Kind: controller.KindCall, Agent: c.Agent})
	writeJSON(w, map[string]bool{"ok": true}, nil)
}

// callMessage is a call in words, for logs read as text.
func callMessage(c controller.Call) string {
	var b strings.Builder
	fmt.Fprintf(&b, "coding agent %s called %s", c.Agent, c.Tool)
	keys := make([]string, 0, len(c.Args))
	for k := range c.Args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, " %s=%v", k, c.Args[k])
	}
	fmt.Fprintf(&b, " (%s)", (time.Duration(c.Ms) * time.Millisecond).String())
	if c.Error != "" {
		b.WriteString(": error: " + c.Error)
	}
	return b.String()
}

// boundArgs keeps a call's scalar arguments, a few at most, short.
func boundArgs(in map[string]any) map[string]any {
	keys := make([]string, 0, len(in))
	for k := range in {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := map[string]any{}
	for _, k := range keys {
		if len(out) == maxCallArgs {
			break
		}
		switch v := in[k].(type) {
		case string:
			out[k] = firstLine(v, 80)
		case float64, bool:
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// firstLine is s's first line, cut to at most n bytes, at a rune's start, with an ellipsis.
func firstLine(s string, n int) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if len(s) > n {
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		s = s[:n] + "…"
	}
	return s
}

// get is the attached agent id.
func (b *codingBook) get(id int) (CodingAgent, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	a, ok := b.m[id]
	return a, ok
}

// RecordCodingCall reports a tool call of the attached agent id.
func (cl *Client) RecordCodingCall(ctx context.Context, id int, c controller.Call) error {
	return cl.do(ctx, "POST", "/v1/coding/"+strconv.Itoa(id)+"/call", c, nil)
}

// projectDirs is each project's name and directory, all ProjectFor needs:
// cheaper than Info, which also asks every link.
func (d *Daemon) projectDirs() []ProjectInfo {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]ProjectInfo, 0, len(d.projects))
	for _, p := range d.projects {
		out = append(out, ProjectInfo{Name: p.name, Dir: filepath.Dir(p.file)})
	}
	return out
}
