package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"

	"displacer.sh/displacer/internal/controller"
)

// The snapshot is every running instance's status, kept by a loop so that
// clients never wait on the nodes: it reads them all again every few
// seconds while someone is reading, soon after each daemon event, and when
// a read finds its data older than a moment. A node that doesn't answer
// holds up the loop, never a client; what it last said stays, and AsOf
// says how old the snapshot is. Watchers hear after every read, with the
// instances whose status changed, so they re-read instead of rebuilding
// state from events.
//
// Actions (place, fork, sync, …) still run live; their events start a read.

// The snapshot's pacing: a status older than snapStale asks for a new
// read, one instance's read in the loop gets snapTimeout, events within
// snapDebounce start one read, and with nobody reading for snapIdle the
// loop rests instead of reading every snapEvery.
const (
	snapStale    = 2 * time.Second
	snapTimeout  = 20 * time.Second
	snapDebounce = 150 * time.Millisecond
	snapIdle     = time.Minute
	snapEvery    = 5 * time.Second
)

// StatusSource is what a Snapshot reads: *Daemon has it, and so does the
// UI's demo world.
type StatusSource interface {
	Info() Info
	Status(ctx context.Context, id string) (controller.Status, error)
	Subscribe(project string) (<-chan controller.Event, func())
}

// Notice is what a Snapshot's watcher hears after a read: the instances
// whose status changed (empty when none did) and the snapshot's age.
type Notice struct {
	Changed []string  `json:"changed,omitempty"`
	AsOf    time.Time `json:"asOf,omitzero"`
}

// Snapshot keeps each instance's status. Run is its loop.
type Snapshot struct {
	src   StatusSource
	every time.Duration

	mu       sync.Mutex
	status   map[string]*snapCell
	wanted   time.Time // when someone last read the snapshot
	watchers map[chan Notice]struct{}

	poke chan struct{}
}

// snapCell is one instance's last read.
type snapCell struct {
	st  controller.Status
	err error
	at  time.Time // when the read that gave st started
	sum string    // st as JSON, to tell a change
}

// NewSnapshot makes a Snapshot of src's instances, read every `every`
// while wanted (0: 5s).
func NewSnapshot(src StatusSource, every time.Duration) *Snapshot {
	if every <= 0 {
		every = snapEvery
	}
	return &Snapshot{src: src, every: every, status: map[string]*snapCell{},
		watchers: map[chan Notice]struct{}{}, poke: make(chan struct{}, 1)}
}

// Run reads until ctx ends. One read runs at a time: a read asked for
// while one runs follows it. Run waits for a read in progress before it
// returns.
func (n *Snapshot) Run(ctx context.Context) {
	events, unsubscribe := n.src.Subscribe("")
	defer unsubscribe()
	tick := time.NewTicker(n.every)
	defer tick.Stop()
	done := make(chan struct{})
	running, again := false, false
	read := func() {
		if running {
			again = true
			return
		}
		running = true
		go func() { n.readAll(ctx); done <- struct{}{} }()
	}
	var due <-chan time.Time
	soon := func() {
		if due == nil {
			due = time.After(snapDebounce)
		}
	}
	read()
	for {
		select {
		case <-ctx.Done():
			if running {
				<-done
			}
			return
		case _, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			soon()
		case <-n.poke:
			soon()
		case <-due:
			due = nil
			read()
		case <-tick.C:
			if n.interested() {
				read()
			}
		case <-done:
			running = false
			if again {
				again = false
				read()
			}
		}
	}
}

// interested says whether anyone watches the snapshot or read it lately.
func (n *Snapshot) interested() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.watchers) > 0 || time.Since(n.wanted) < snapIdle
}

// ask has the loop read again soon.
func (n *Snapshot) ask() {
	select {
	case n.poke <- struct{}{}:
	default:
	}
}

// readAll reads every instance's status, then tells the watchers.
func (n *Snapshot) readAll(ctx context.Context) {
	ids := map[string]bool{}
	for _, p := range n.src.Info().Projects {
		ids[p.Name] = true
	}
	var mu sync.Mutex
	var changed []string
	var wg sync.WaitGroup
	for id := range ids {
		wg.Go(func() {
			if n.read(ctx, id) {
				mu.Lock()
				changed = append(changed, id)
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	n.mu.Lock()
	for id := range n.status {
		if !ids[id] {
			delete(n.status, id)
			changed = append(changed, id)
		}
	}
	n.mu.Unlock()
	sort.Strings(changed)
	n.notify(changed)
}

// read reads one instance's status into the snapshot, saying whether it
// changed. A read that times out keeps what the last one said.
func (n *Snapshot) read(ctx context.Context, id string) bool {
	at := time.Now()
	rctx, cancel := context.WithTimeout(ctx, snapTimeout)
	st, err := n.src.Status(rctx, id)
	cancel()
	if ctx.Err() != nil {
		return false
	}
	return n.put(id, st, err, at)
}

// put stores a read that started at, saying whether the status changed.
// A read older than the one stored is dropped, and so is a timeout after
// a good read, which keeps what that read said.
func (n *Snapshot) put(id string, st controller.Status, err error, at time.Time) bool {
	sum := ""
	if err == nil {
		b, _ := json.Marshal(st)
		sum = string(b)
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	c := n.status[id]
	if c != nil && c.at.After(at) {
		return false
	}
	if err != nil && c != nil && c.err == nil && errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if c != nil && c.sum == sum && errors.Is(c.err, err) {
		c.at = at
		return false
	}
	n.status[id] = &snapCell{st: st, err: err, at: at, sum: sum}
	return true
}

// Status is id's status from the snapshot and when it was read, asking for
// a new read when it is older than a moment. An instance the snapshot
// hasn't read yet is read now.
func (n *Snapshot) Status(ctx context.Context, id string) (controller.Status, time.Time, error) {
	n.mu.Lock()
	n.wanted = time.Now()
	c := n.status[id]
	n.mu.Unlock()
	if c != nil {
		if time.Since(c.at) > snapStale {
			n.ask()
		}
		return c.st, c.at, c.err
	}
	at := time.Now()
	st, err := n.src.Status(ctx, id)
	if ctx.Err() == nil {
		n.put(id, st, err, at)
	}
	return st, at, err
}

// Statuses is every status the snapshot holds that read without error, by
// instance.
func (n *Snapshot) Statuses() map[string]controller.Status {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.wanted = time.Now()
	out := make(map[string]controller.Status, len(n.status))
	for id, c := range n.status {
		if c.err == nil {
			out[id] = c.st
		}
	}
	return out
}

// AsOf is when the oldest status in the snapshot was read; zero if none.
func (n *Snapshot) AsOf() time.Time {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.asOfLocked()
}

// asOfLocked is AsOf with n.mu held.
func (n *Snapshot) asOfLocked() time.Time {
	var t time.Time
	for _, c := range n.status {
		if t.IsZero() || c.at.Before(t) {
			t = c.at
		}
	}
	return t
}
