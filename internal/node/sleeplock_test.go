package node

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestSleepBook_ForgetDuringLock_StillExclusive takes and releases one
// container's lock from many goroutines while forget keeps dropping what
// the book knows of it. The lock must stay exclusive and every unlock
// must return: forget may not drop a lock someone is taking or holds.
func TestSleepBook_ForgetDuringLock_StillExclusive(t *testing.T) {
	var b sleepBook
	var held, worst atomic.Int32
	stop := make(chan struct{})
	var forgets sync.WaitGroup
	forgets.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
				b.forget(nil)
			}
		}
	})
	var lockers sync.WaitGroup
	for range 8 {
		lockers.Go(func() {
			for range 2000 {
				if !b.tryLock("c") {
					continue
				}
				if n := held.Add(1); n > worst.Load() {
					worst.Store(n)
				}
				held.Add(-1)
				b.unlock("c")
			}
		})
	}
	done := make(chan struct{})
	go func() { lockers.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("an unlock hung: forget dropped a held lock")
	}
	close(stop)
	forgets.Wait()
	if w := worst.Load(); w > 1 {
		t.Fatalf("%d goroutines held the lock at once", w)
	}
}
