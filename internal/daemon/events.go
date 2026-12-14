package daemon

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/eventlog"
)

// backlog is how many recent events the daemon keeps in memory for
// clients that attach late, and reads back from disk when it starts.
const backlog = 200

// eventLine is an event as the daemon's event log keeps it: the node it
// happened on travels with it, for logs collected from several machines.
type eventLine struct {
	Node string `json:"node"`
	controller.Event
}

// openEvents opens the event log in cfg.EventsDir and reads its newest
// events back as the backlog. Without a log, events are only kept in
// memory; that is logged, not fatal.
func (d *Daemon) openEvents() {
	o := eventlog.Options{Dir: d.cfg.EventsDir(), MaxAge: d.cfg.Events.MaxAge,
		MaxSize: int64(d.cfg.Events.MaxSize), Log: d.log}
	if d.cfg.Events.Stdout {
		o.Stdout = os.Stdout
	}
	l, err := eventlog.Open(o)
	if err != nil {
		d.log.Warn("event log: events are kept in memory only", "err", err)
		return
	}
	lines, err := l.Tail(backlog)
	if err != nil {
		d.log.Warn("event log: reading back history", "err", err)
	}
	evs := make([]controller.Event, 0, len(lines))
	for _, line := range lines {
		var e controller.Event
		if json.Unmarshal(line, &e) == nil {
			evs = append(evs, controller.Upgrade(e))
		}
	}
	d.mu.Lock()
	d.evlog, d.events = l, append(evs, d.events...)
	d.mu.Unlock()
}

// closeEvents closes the event log, if one is open.
func (d *Daemon) closeEvents() {
	d.mu.Lock()
	l := d.evlog
	d.mu.Unlock()
	if l != nil {
		_ = l.Close()
	}
}

// note publishes a daemon-wide event and logs it.
func (d *Daemon) note(format string, args ...any) {
	d.noteAbout(controller.Event{}, format, args...)
}

// noteAbout is note with what the event is about (its kind, a machine,
// an outcome): a note when a says no kind.
func (d *Daemon) noteAbout(a controller.Event, format string, args ...any) {
	a.Time, a.Message = time.Now(), fmt.Sprintf(format, args...)
	if a.Kind == "" {
		a.Kind = controller.KindNote
	}
	d.publish(a)
	d.log.Info(a.Message)
}

// noteAboutAsync is noteAbout from a context that may hold another lock.
func (d *Daemon) noteAboutAsync(a controller.Event, format string, args ...any) {
	d.goTracked(func() { d.noteAbout(a, format, args...) })
}

// lifecycle publishes an instance's move to state (controller.State*).
func (d *Daemon) lifecycle(id, state, msg string) {
	e := controller.Event{Time: time.Now(), Project: id, Message: msg, State: state, Kind: controller.KindState}
	if state == controller.StateFailed {
		e.Outcome = controller.OutcomeFailed
	}
	d.publish(e)
	d.log.Info(msg)
}

// publish writes e to the event log and the backlog and sends it to every
// subscriber that wants it. A subscriber whose buffer is full misses the
// event rather than block the daemon.
func (d *Daemon) publish(e controller.Event) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.evlog != nil {
		d.evlog.Write(eventLine{Node: d.nodeName, Event: e})
	}
	d.events = append(d.events, e)
	if len(d.events) > backlog {
		d.events = d.events[len(d.events)-backlog:]
	}
	for ch, proj := range d.subs {
		if proj != "" && e.Project != proj {
			continue
		}
		select {
		case ch <- e:
		default:
		}
	}
}

// subscribe returns a channel of new events, one project's or all of them
// when project is "", and the func that ends the subscription.
func (d *Daemon) subscribe(project string) (chan controller.Event, func()) {
	ch := make(chan controller.Event, 64)
	d.mu.Lock()
	d.subs[ch] = project
	d.mu.Unlock()
	return ch, func() {
		d.mu.Lock()
		delete(d.subs, ch)
		d.mu.Unlock()
	}
}
