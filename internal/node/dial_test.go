package node

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
)

// TestDial_RetargetDuringDial_NoRace dials a service through its proxy
// while a move retargets that proxy. Run with -race: Dial must read the
// target under the proxy's lock.
func TestDial_RetargetDuringDial_NoRace(t *testing.T) {
	_, eng := newFakeDocker(t)
	errPeer := errors.New("peer")
	r := New(eng, "laptop", func(context.Context, string, string, string, string, int) (net.Conn, error) {
		return nil, errPeer
	}, Options{})
	px := &proxy{target: "devbox", project: "app"}
	r.proxies["app/api"] = px

	var wg sync.WaitGroup
	wg.Go(func() {
		for i := range 200 {
			if i%2 == 0 {
				px.retarget("pg", "app", false)
			} else {
				px.retarget("devbox", "app", false)
			}
		}
	})
	for range 200 {
		if _, err := r.Dial(t.Context(), "app", "api", 80); !errors.Is(err, errPeer) {
			t.Fatalf("Dial = %v, want the peer's error", err)
		}
	}
	wg.Wait()
}
