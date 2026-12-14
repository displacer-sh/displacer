package device

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestOfferMachine_AfterClose_Refused offers a machine to a closed
// device. Close has already waited for the device's goroutines, so the
// offer must not start one to serve the machine's session, nor be kept.
func TestOfferMachine_AfterClose_Refused(t *testing.T) {
	t.Parallel()
	d := soloDevice(t, nil)
	f := newFakeMachine(t, "devbox", "code")
	d.Close()
	if _, err := d.OfferMachine(t.Context(), f.name, f.addr, "code"); !errors.Is(err, errClosed) {
		t.Fatalf("OfferMachine after Close = %v, want errClosed", err)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.offers) != 0 {
		t.Fatalf("offers kept after Close: %v", d.offers)
	}
}

// TestBeginJoin_AfterClose_EndsJoin starts waiting for a join on a closed
// device. It must not start a goroutine Close no longer waits for, and
// WaitJoin must say why it ended.
func TestBeginJoin_AfterClose_EndsJoin(t *testing.T) {
	t.Parallel()
	d := openDevice(t, t.TempDir(), identity(t), Options{})
	d.Close()
	d.beginJoin(JoinRequest{Team: "t", ID: 1})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := d.WaitJoin(ctx); !errors.Is(err, errClosed) {
		t.Fatalf("WaitJoin = %v, want errClosed", err)
	}
}

// TestLeave_WhileCalling_NeverReachesClosedControlPlane calls the team of
// one's control plane while Leave runs. Each call reaches it while it is
// open, or finds no team: Leave forgets the control plane before it
// closes it.
func TestLeave_WhileCalling_NeverReachesClosedControlPlane(t *testing.T) {
	t.Parallel()
	for range 20 {
		d := soloDevice(t, nil)
		tf, _ := d.Team()
		team := tf.Team
		done := make(chan struct{})
		errs := make(chan error, 1)
		go func() {
			defer close(errs)
			for {
				select {
				case <-done:
					return
				default:
				}
				c, err := d.caller(t.Context())
				if err == nil {
					_, err = c.Sync(t.Context(), team, 0)
				}
				if err != nil && !errors.Is(err, ErrNoTeam) {
					errs <- err
					return
				}
			}
		}()
		time.Sleep(time.Millisecond)
		if err := d.Leave(); err != nil {
			t.Fatal(err)
		}
		close(done)
		if err := <-errs; err != nil {
			t.Fatalf("a call during Leave: %v", err)
		}
	}
}
