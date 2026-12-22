package controller

import (
	"context"
	"sync"
	"time"

	"displacer.sh/displacer/internal/wire"
)

// Advice and new forks name the default server only for what it can run.
// Status asks for advice every few seconds, so what the server said it can
// do is reused for a while. Placing a service asks again (validate).

// capsReuse is how long a server's answer about what it can do is reused:
// an agent that was updated is offered services this much later at most.
const capsReuse = 30 * time.Second

// capsTimeout bounds asking a server what it can do.
const capsTimeout = 2 * time.Second

// capsCache is the default server's last answer.
type capsCache struct {
	mu   sync.Mutex
	at   time.Time // when it was asked; zero: never
	caps wire.Caps
	ok   bool // it answered
}

// remoteRefuses returns a function that reports whether the default server
// can't run a service, or one that goes with it. A server that isn't
// connected or doesn't answer refuses nothing: nothing is known against it.
// c.mu must not be held.
func (c *Controller) remoteRefuses(ctx context.Context) func(svc string) bool {
	caps, ok := c.remoteCaps(ctx)
	return func(svc string) bool {
		if !ok {
			return false
		}
		for _, name := range append([]string{svc}, c.proj.NetworkSharers(svc)...) {
			if s := c.proj.Services[name]; s != nil && canRun(s, name, c.remote, caps) != nil {
				return true
			}
		}
		return false
	}
}

// remoteCaps is what the default server can do, and whether that's known.
func (c *Controller) remoteCaps(ctx context.Context) (wire.Caps, bool) {
	if c.remote == "" || c.remote == c.localName() || !c.nodes.Info(c.remote).Connected {
		return wire.Caps{}, false
	}
	cc := &c.remoteCan
	cc.mu.Lock()
	defer cc.mu.Unlock()
	if !cc.at.IsZero() && time.Since(cc.at) < capsReuse {
		return cc.caps, cc.ok
	}
	ctx, cancel := context.WithTimeout(ctx, capsTimeout)
	defer cancel()
	caps, err := c.nodeFor(c.remote).Caps(ctx)
	cc.at, cc.caps, cc.ok = time.Now(), caps, err == nil
	return cc.caps, cc.ok
}
