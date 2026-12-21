package hold

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestGatePass_NotHolding_GoesAtOnce(t *testing.T) {
	var g Gate
	done := make(chan struct{})
	go func() {
		g.Pass(t.Context())()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("an open gate made a connection wait")
	}
}

// TestGateRelease_ManyHeld_GoAFewAtATime holds 200 connections, as a move
// does when a caller opens one every 50 ms, and checks that on release no
// more than Turns are open at once while each closes quickly.
func TestGateRelease_ManyHeld_GoAFewAtATime(t *testing.T) {
	g := Gate{Turns: 8, Turn: time.Second}
	g.Hold()
	var open, most, through atomic.Int32
	var wg sync.WaitGroup
	for range 200 {
		wg.Go(func() {
			done := g.Pass(t.Context())
			n := open.Add(1)
			for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
			}
			time.Sleep(time.Millisecond)
			open.Add(-1)
			through.Add(1)
			done()
		})
	}
	time.Sleep(50 * time.Millisecond)
	if n := through.Load(); n != 0 {
		t.Fatalf("%d went through while held", n)
	}
	g.Release()
	wg.Wait()
	if m := most.Load(); m > 8 {
		t.Errorf("%d were open at once, want at most 8", m)
	}
}

// TestGateRelease_LongLived_TurnEndsAfterTurn: a pool's connections stay
// open; each gives its turn back after Turn, so all of them get through.
func TestGateRelease_LongLived_TurnEndsAfterTurn(t *testing.T) {
	g := Gate{Turns: 2, Turn: 20 * time.Millisecond}
	g.Hold()
	var through atomic.Int32
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			_ = g.Pass(t.Context()) // never closed during the test
			through.Add(1)
		})
	}
	time.Sleep(10 * time.Millisecond)
	start := time.Now()
	g.Release()
	wg.Wait()
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("10 long-lived connections took %v to get through", d)
	}
}

func TestGatePass_Max_GoesAnyway(t *testing.T) {
	g := Gate{Max: 20 * time.Millisecond}
	g.Hold()
	done := make(chan struct{})
	go func() {
		g.Pass(t.Context())()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("a held connection waited past Max")
	}
}

func TestGatePass_CtxEnds_Returns(t *testing.T) {
	var g Gate
	g.Hold()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	g.Pass(ctx)()
}

func TestGateHold_Twice_ReportsOnlyTheFirst(t *testing.T) {
	var g Gate
	if !g.Hold() || g.Hold() || !g.Holding() {
		t.Fatal("Hold didn't report the first hold only")
	}
	g.Release()
	g.Release()
	if g.Holding() {
		t.Fatal("still holding after Release")
	}
}

// TestGateDrain_RecentConnection_WaitsForIt: a connection let through just
// before the hold (one still in its handshake when a move begins) is
// waited for before the old copy stops.
func TestGateDrain_RecentConnection_WaitsForIt(t *testing.T) {
	g := Gate{Recent: 2 * time.Second}
	done := g.Pass(t.Context())
	g.Hold()
	closed := make(chan time.Time, 1)
	go func() {
		time.Sleep(100 * time.Millisecond)
		closed <- time.Now()
		done()
	}()
	g.Drain(t.Context())
	end := time.Now()
	if at := <-closed; end.Before(at) {
		t.Error("Drain returned before the recent connection closed")
	}
}

func TestGateDrain_Bounded(t *testing.T) {
	g := Gate{Recent: 50 * time.Millisecond}
	_ = g.Pass(t.Context()) // stays open
	g.Hold()
	start := time.Now()
	g.Drain(t.Context())
	if d := time.Since(start); d > time.Second {
		t.Errorf("Drain waited %v for a connection that stays open", d)
	}
}

func TestGateDrain_OldConnection_NotWaitedFor(t *testing.T) {
	g := Gate{Recent: 30 * time.Millisecond}
	_ = g.Pass(t.Context()) // a pool's, open long before the move
	time.Sleep(60 * time.Millisecond)
	g.Hold()
	start := time.Now()
	g.Drain(t.Context())
	if d := time.Since(start); d > 20*time.Millisecond {
		t.Errorf("Drain waited %v for an old connection", d)
	}
}
