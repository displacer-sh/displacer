// Package hold makes new connections to a moving service wait, and lets
// them go when it is ready on its new node.
//
// A Gate stands in front of one service's new connections, in a host route
// or a node's proxy. While it holds, new connections wait. On release
// they go a few at a time, so a service with a connection limit, such as
// Postgres with its 100, isn't handed every caller of a long move at once.
// Before the old copy stops, Drain waits for the connections the gate let
// through just before the hold, so one still in its handshake isn't cut.
package hold

import (
	"context"
	"sync"
	"time"
)

// Defaults for a Gate's zero fields.
const (
	// DefaultMax bounds how long a connection waits for a moving service.
	DefaultMax = 10 * time.Minute
	// DefaultTurns is how many held connections go through at once on
	// release.
	DefaultTurns = 16
	// DefaultTurn is the longest one held connection keeps its turn: until
	// it closes or this long has passed, so a pool's long-lived connections
	// still go through quickly.
	DefaultTurn = 250 * time.Millisecond
	// DefaultRecent is how young a connection Drain waits for, and how long
	// it waits for them at most.
	DefaultRecent = time.Second
)

// Gate holds one service's new connections. The zero Gate lets every
// connection through and uses the defaults above.
type Gate struct {
	Max    time.Duration
	Turns  int
	Turn   time.Duration
	Recent time.Duration

	mu    sync.Mutex
	held  chan struct{}
	turns chan struct{}
	open  map[*passed]struct{}
}

// passed is one connection the gate let through without holding it.
type passed struct {
	at     time.Time
	closed chan struct{}
}

// Hold makes new connections wait until Release. It reports whether the
// gate wasn't holding already.
func (g *Gate) Hold() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.held != nil {
		return false
	}
	g.held = make(chan struct{})
	return true
}

// Release lets the waiting connections go, a few at a time.
func (g *Gate) Release() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.held != nil {
		close(g.held)
		g.held = nil
	}
}

// Holding reports whether new connections wait.
func (g *Gate) Holding() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.held != nil
}

// Pass is a new connection's way through. While the gate holds it waits
// for Release (or Max, or ctx), then for a turn. It returns done, which
// the caller calls once the connection has closed (or failed to open).
func (g *Gate) Pass(ctx context.Context) (done func()) {
	g.mu.Lock()
	held := g.held
	if held == nil {
		p := &passed{at: time.Now(), closed: make(chan struct{})}
		if g.open == nil {
			g.open = map[*passed]struct{}{}
		}
		g.open[p] = struct{}{}
		g.mu.Unlock()
		return sync.OnceFunc(func() {
			g.mu.Lock()
			delete(g.open, p)
			g.mu.Unlock()
			close(p.closed)
		})
	}
	g.mu.Unlock()
	t := time.NewTimer(or(g.Max, DefaultMax))
	defer t.Stop()
	select {
	case <-held:
	case <-t.C:
	case <-ctx.Done():
		return func() {}
	}
	return g.takeTurn(ctx)
}

// takeTurn waits for one of Turns turns and gives it back when done is
// called or Turn has passed.
func (g *Gate) takeTurn(ctx context.Context) func() {
	turns := g.turnsChan()
	select {
	case turns <- struct{}{}:
	case <-ctx.Done():
		return func() {}
	}
	end := sync.OnceFunc(func() { <-turns })
	t := time.AfterFunc(or(g.Turn, DefaultTurn), end)
	return func() {
		t.Stop()
		end()
	}
}

func (g *Gate) turnsChan() chan struct{} {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.turns == nil {
		n := g.Turns
		if n <= 0 {
			n = DefaultTurns
		}
		g.turns = make(chan struct{}, n)
	}
	return g.turns
}

// Drain waits for the connections the gate let through within Recent
// before it to close, for up to Recent (or ctx). Called once the gate
// holds and before the service's old copy stops, it lets a connection
// that was still opening when the move began finish there rather than be
// cut by the stop. Older connections, such as a pool's, aren't waited for.
func (g *Gate) Drain(ctx context.Context) {
	recent := or(g.Recent, DefaultRecent)
	g.mu.Lock()
	now := time.Now()
	var wait []chan struct{}
	for p := range g.open {
		if now.Sub(p.at) < recent {
			wait = append(wait, p.closed)
		}
	}
	g.mu.Unlock()
	if len(wait) == 0 {
		return
	}
	t := time.NewTimer(recent)
	defer t.Stop()
	for _, ch := range wait {
		select {
		case <-ch:
		case <-t.C:
			return
		case <-ctx.Done():
			return
		}
	}
}

func or(d, def time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return def
}
