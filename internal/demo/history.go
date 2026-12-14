package demo

import (
	"sync"
	"time"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/daemon"
)

// Activity's reads on the demo world: its history, paged as the daemon
// pages its log, and when the person last looked. The history is in the
// controller's words, as a log from before events were structured; paging
// Upgrades it, which shows such a log still reads.

// EventHistory is a page of the world's history: its History when it has
// one, else its recent events.
func (b *Backend) EventHistory(q daemon.HistoryQuery) (daemon.EventPage, error) {
	if h, ok := b.World.(interface{ History() []controller.Event }); ok {
		return daemon.PageOf(h.History(), q), nil
	}
	return daemon.PageOf(b.RecentEvents(""), q), nil
}

// looks is when the person looked, as Activity marks it. It is the one
// change the demo keeps, in memory: the page marks it on every visit, and
// an answer of "changes nothing" there would be noise.
type looks struct {
	mu     sync.Mutex
	last   time.Time
	looked map[string]time.Time
}

// lookPrefs fills p's looks: the world's last look, then any marked since.
func (b *Backend) lookPrefs(p *daemon.Prefs) {
	if l, ok := b.World.(interface{ LastLooked() time.Time }); ok {
		p.LastLooked = l.LastLooked()
	}
	b.looks.mu.Lock()
	defer b.looks.mu.Unlock()
	if !b.looks.last.IsZero() {
		p.LastLooked = b.looks.last
	}
	for k, t := range b.looks.looked {
		if p.Looked == nil {
			p.Looked = map[string]time.Time{}
		}
		p.Looked[k] = t
	}
}

// look marks the looks c names; ok is false when c changes anything else.
func (b *Backend) look(c daemon.PrefsChange) (ok bool) {
	if c.Looked == nil || c.Pin != "" || c.Unpin != "" || c.Pinned != nil || c.Dismiss != "" {
		return false
	}
	now := time.Now()
	b.looks.mu.Lock()
	defer b.looks.mu.Unlock()
	for k, t := range c.Looked {
		if t.IsZero() || t.After(now) {
			t = now
		}
		if k == "" {
			b.looks.last = t
			continue
		}
		if b.looks.looked == nil {
			b.looks.looked = map[string]time.Time{}
		}
		b.looks.looked[k] = t
	}
	return true
}
