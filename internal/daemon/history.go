package daemon

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/marks"
)

// Event history, paged: GET /v1/events/history for what happened and
// GET /v1/coding/calls for coding agents' tool calls, both read back from
// the event log on disk, newest first. Calls are kept apart because an
// agent makes many (a status read every few seconds) and they would crowd
// a page of history out. Each event is Upgraded, so a log written before
// events were structured reads as structured.

// Page sizes: the default and the most one request may ask for.
const (
	historyLimit    = 500
	historyLimitMax = 5000
)

// HistoryQuery says which events a page of history holds.
type HistoryQuery struct {
	// Project is a project (all its instances) or one instance; "" is
	// every event, the daemon's own included.
	Project string
	// Before and After bound the events' times, both exclusive; zero is
	// no bound. A page's oldest event's time is the next page's Before.
	Before, After time.Time
	// Limit is the most events in the page.
	Limit int
	// Calls asks for coding agents' calls only; otherwise they are left out.
	Calls bool
}

// EventPage is a page of history.
type EventPage struct {
	Events []controller.Event `json:"events"` // newest first
	// More says older events match: ask again with Before set to the
	// oldest event's time.
	More bool `json:"more"`
	// Marks are what the page's agents and services show; the routes fill
	// them in.
	Marks *PageMarks `json:"marks,omitempty"`
}

// Keeps is whether q's page holds e.
func (q HistoryQuery) Keeps(e controller.Event) bool {
	if q.Calls != (e.Call != nil) {
		return false
	}
	if q.Project != "" && e.Project != q.Project && !strings.HasPrefix(e.Project, q.Project+".") {
		return false
	}
	if !q.Before.IsZero() && !e.Time.Before(q.Before) {
		return false
	}
	return q.After.IsZero() || e.Time.After(q.After)
}

// PageOf is q's page of events (in any order), for history kept in memory.
func PageOf(events []controller.Event, q HistoryQuery) EventPage {
	var keep []controller.Event
	for _, e := range events {
		if e = controller.Upgrade(e); q.Keeps(e) {
			keep = append(keep, e)
		}
	}
	slices.SortStableFunc(keep, func(a, b controller.Event) int { return b.Time.Compare(a.Time) })
	p := EventPage{Events: keep, More: len(keep) > q.Limit}
	if p.More {
		p.Events = keep[:q.Limit]
	}
	if p.Events == nil {
		p.Events = []controller.Event{}
	}
	return p
}

// EventHistory is a page of the event log, or of the backlog in memory
// when there is no log.
func (d *Daemon) EventHistory(q HistoryQuery) (EventPage, error) {
	d.mu.Lock()
	l := d.evlog
	d.mu.Unlock()
	if l == nil {
		return PageOf(d.RecentEvents(""), q), nil
	}
	var kept []controller.Event
	lines, more, err := l.Newest(q.Limit, func(line json.RawMessage) bool {
		var e controller.Event
		if json.Unmarshal(line, &e) != nil {
			return false
		}
		e = controller.Upgrade(e)
		if !q.Keeps(e) {
			return false
		}
		kept = append(kept, e)
		return true
	})
	if err != nil {
		return EventPage{}, err
	}
	p := EventPage{Events: kept[:len(lines)], More: more}
	if p.Events == nil {
		p.Events = []controller.Event{}
	}
	return p, nil
}

// historyQuery reads a HistoryQuery from a request's query string.
func historyQuery(r *http.Request, calls bool) (HistoryQuery, error) {
	v := r.URL.Query()
	q := HistoryQuery{Project: v.Get("project"), Limit: historyLimit, Calls: calls}
	for _, b := range []struct {
		name string
		to   *time.Time
	}{{"before", &q.Before}, {"after", &q.After}} {
		if s := v.Get(b.name); s != "" {
			t, err := time.Parse(time.RFC3339Nano, s)
			if err != nil {
				return q, fmt.Errorf("%s: %q isn't an RFC 3339 time", b.name, s)
			}
			*b.to = t
		}
	}
	if s := v.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			return q, fmt.Errorf("limit: %q isn't a positive number", s)
		}
		q.Limit = min(n, historyLimitMax)
	}
	return q, nil
}

// historyRoutes: GET /v1/events/history and GET /v1/coding/calls, each
// ?project=&before=&after=&limit=.
func historyRoutes(mux *http.ServeMux, b Backend) {
	for path, calls := range map[string]bool{"/v1/events/history": false, "/v1/coding/calls": true} {
		get(mux, path, func(r *http.Request) (any, error) {
			q, err := historyQuery(r, calls)
			if err != nil {
				return nil, err
			}
			p, err := b.EventHistory(q)
			if err == nil {
				p.Marks = marksOf(p, b.Snapshot().Statuses())
			}
			return p, err
		})
	}
}

// PageMarks are the marks a page's coding agents and services show, as
// internal/marks judges them, so the app draws what the daemon decides.
type PageMarks struct {
	Agents   map[string]marks.Mark `json:"agents"`   // by the agent's name, as events give it
	Services map[string]marks.Mark `json:"services"` // by "instance/service"
}

// marksOf is the marks of p's agents and services: a service's from its
// instance's status in statuses (or its base's), else from its name alone.
func marksOf(p EventPage, statuses map[string]controller.Status) *PageMarks {
	m := &PageMarks{Agents: map[string]marks.Mark{}, Services: map[string]marks.Mark{}}
	for _, e := range p.Events {
		if a := e.Agent; a != "" {
			if _, ok := m.Agents[a]; !ok {
				m.Agents[a] = agentMark(a)
			}
		}
		if e.Service == "" || e.Project == "" {
			continue
		}
		k := e.Project + "/" + e.Service
		if _, ok := m.Services[k]; !ok {
			m.Services[k] = marks.Service(serviceIn(statuses, e.Project, e.Service))
		}
	}
	return m
}

// serviceIn is svc's status in instance id, or in id's base; else a status
// with only its name.
func serviceIn(statuses map[string]controller.Status, id, svc string) controller.ServiceStatus {
	base, _, _ := strings.Cut(id, ".")
	for _, in := range []string{id, base} {
		for _, s := range statuses[in].Services {
			if s.Service == svc {
				return s
			}
		}
	}
	return controller.ServiceStatus{Service: svc}
}

// agentMark is a coding agent's mark from its name: its maker's, else
// displacer's agent glyph.
func agentMark(name string) marks.Mark {
	if slug, shown, ok := marks.Agent(name, ""); ok {
		if slug != "" {
			return marks.Mark{Slug: slug, Title: shown}
		}
		name = shown
	}
	return marks.Mark{Cat: "agent", Title: name}
}
