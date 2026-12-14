package mesh

import (
	"strings"
	"time"
)

// Attempt is one way of reaching a node that was tried, and how it failed.
//
// A link that is down remembers why: the address or relay each try went
// to and what it said, and since when the link has been down. Every surface
// that shows a node (ls, the app, doctor) reads this rather than the log,
// so a node that can't be reached says why.
type Attempt struct {
	// Addr is the address dialed directly, or "" for a relay.
	Addr string `json:"addr,omitempty"`
	// Via is the relay asked to reach the node, or "" for a direct dial.
	Via string `json:"via,omitempty"`
	// Err is how the try failed.
	Err string `json:"err"`
}

// String is the attempt in one line: where it went and how it failed.
func (a Attempt) String() string {
	if a.Via != "" {
		return "via " + a.Via + ": " + a.Err
	}
	return a.Addr + ": " + a.Err
}

// attemptsSummary is the attempts in one line, to log a change once.
func attemptsSummary(as []Attempt) string {
	parts := make([]string, len(as))
	for i, a := range as {
		parts[i] = a.String()
	}
	return strings.Join(parts, "; ")
}

// recordAttempts keeps the last failed connect's attempts on a link and
// reports whether they differ from the ones before, so maintain logs a
// failure once rather than on every retry.
func (m *Mesh) recordAttempts(name string, as []Attempt) (changed bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.links[name]
	if l == nil {
		return false
	}
	changed = attemptsSummary(l.attempts) != attemptsSummary(as)
	l.attempts = as
	if l.downSince.IsZero() {
		l.downSince = time.Now()
	}
	return changed
}

// markState updates a link's down time when its sessions change. m.mu is
// held.
func (l *link) markState(now time.Time) {
	if len(l.sessions) > 0 {
		l.wasUp, l.downSince, l.attempts = true, time.Time{}, nil
		return
	}
	if l.downSince.IsZero() {
		l.downSince = now
	}
}
