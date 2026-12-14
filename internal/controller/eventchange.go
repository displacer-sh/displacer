package controller

import (
	"fmt"
	"time"
)

// What an event is about, for clients that show it without reading its
// words (the app's Activity). Every field is optional, so older event
// logs, which have only the words, still load; Upgrade (eventlegacy.go)
// reads what it can from those words.

// Event kinds, in Event.Kind.
const (
	KindMove     = "move"     // a service moving to another machine
	KindRebuild  = "rebuild"  // a service rebuilt and restarted where it is
	KindFork     = "fork"     // a worktree's own copy of a service (or of a database server)
	KindUnfork   = "unfork"   // an own copy dropped: the base's again
	KindBuild    = "build"    // an image building for a service
	KindRunning  = "running"  // a service seen running on a machine
	KindNeed     = "need"     // a coding agent asked for a service (displacer_need)
	KindSync     = "sync"     // a worktree catching up with what it changed
	KindState    = "state"    // an instance's lifecycle: Event.State says which
	KindDatabase = "database" // a worktree's or a member's database made, copied or dropped
	KindLink     = "link"     // a link to another machine came, changed or went
	KindCoding   = "coding"   // a coding agent connected (started) or disconnected (done)
	KindCall     = "call"     // a coding agent's tool call: Event.Call
	KindNote     = "note"     // anything else
)

// Outcomes, in Event.Outcome: a change starts and then is done or fails.
// Failed also marks any other event that reports a problem.
const (
	OutcomeStarted = "started"
	OutcomeDone    = "done"
	OutcomeFailed  = "failed"
)

// Change is a service's placement changing: started, then done or failed.
// The controller says it with changed; the event carries it in its own
// fields. Logs written before those fields have it under "change".
type Change struct {
	Kind     string `json:"kind"` // KindMove, KindRebuild, KindFork, KindUnfork
	Service  string `json:"service"`
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
	Outcome  string `json:"outcome"`            // OutcomeStarted, OutcomeDone, OutcomeFailed
	Step     string `json:"step,omitempty"`     // where a failure happened, when known
	Duration string `json:"duration,omitempty"` // a finished change's, as PlaceResult has it
	Error    string `json:"error,omitempty"`    // a failed change's error
}

// Change kinds, as older code and logs name them.
const (
	ChangeMove    = KindMove
	ChangeRebuild = KindRebuild
	ChangeFork    = KindFork
	ChangeUnfork  = KindUnfork
)

// Call is a coding agent's MCP tool call, as its session reported it to
// the daemon (daemon/codingcalls.go).
type Call struct {
	Agent  string         `json:"agent"` // the agent's name, as it gave it
	Tool   string         `json:"tool"`
	Args   map[string]any `json:"args,omitempty"`
	Result string         `json:"result,omitempty"` // the first line of what it returned
	Error  string         `json:"error,omitempty"`
	Ms     int64          `json:"ms"` // how long it took
}

// With is e with ch's fields.
func (e Event) With(ch Change) Event {
	e.Kind, e.Service, e.From, e.To = ch.Kind, ch.Service, ch.From, ch.To
	e.Outcome, e.Step, e.Duration, e.Error = ch.Outcome, ch.Step, ch.Duration, ch.Error
	return e
}

// changed is an event about a change, with its words.
func (c *Controller) changed(ch Change, format string, args ...any) {
	c.emit(Event{Time: time.Now(), Project: c.id, Message: fmt.Sprintf(format, args...)}.With(ch))
}

// say is an event about what a says (its kind, service, machines,
// outcome), with its words.
func (c *Controller) say(a Event, format string, args ...any) {
	a.Time, a.Project, a.Message = time.Now(), c.id, fmt.Sprintf(format, args...)
	if a.Kind == "" {
		a.Kind = KindNote
	}
	c.emit(a)
}

// problem is a note that reports something going wrong.
func (c *Controller) problem(format string, args ...any) {
	c.say(Event{Outcome: OutcomeFailed}, format, args...)
}
