package daemon

import (
	"context"
	"sync"
	"testing"
	"time"

	"displacer.sh/displacer/internal/controller"
)

// snapSource is a StatusSource of one instance, "demo", whose one service
// is in state after delay; it counts the reads.
type snapSource struct {
	mu    sync.Mutex
	delay time.Duration
	state string
	fail  error
	reads int
	ch    chan controller.Event
}

func newSnapSource(state string) *snapSource {
	return &snapSource{state: state, ch: make(chan controller.Event, 8)}
}

func (s *snapSource) Info() Info {
	return Info{Projects: []ProjectInfo{{Name: "demo", Project: "demo", Instance: "base", State: "up"}}}
}

func (s *snapSource) Status(ctx context.Context, id string) (controller.Status, error) {
	s.mu.Lock()
	delay, state, fail := s.delay, s.state, s.fail
	s.reads++
	s.mu.Unlock()
	select {
	case <-time.After(delay):
	case <-ctx.Done():
		return controller.Status{}, ctx.Err()
	}
	if fail != nil {
		return controller.Status{}, fail
	}
	return controller.Status{ID: id, Services: []controller.ServiceStatus{{Service: "api", State: state}}}, nil
}

func (s *snapSource) Subscribe(string) (<-chan controller.Event, func()) { return s.ch, func() {} }

func (s *snapSource) set(f func(s *snapSource)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(s)
}

// runSnapshot starts a Snapshot of src that reads on its own only every
// hour, and stops it when the test ends.
func runSnapshot(t *testing.T, src StatusSource) *Snapshot {
	t.Helper()
	n := NewSnapshot(src, time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Go(func() { n.Run(ctx) })
	t.Cleanup(func() { cancel(); wg.Wait() })
	eventually(t, "the first read", func() bool { return !n.AsOf().IsZero() })
	return n
}

// eventually waits up to 2s for ok.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func stateOf(t *testing.T, n *Snapshot) string {
	t.Helper()
	st, _, err := n.Status(t.Context(), "demo")
	if err != nil {
		t.Fatal(err)
	}
	return st.Services[0].State
}

func TestSnapshotStatus_SlowNodeAndStale_AnswersAtOnceThenNotices(t *testing.T) {
	src := newSnapSource("running")
	n := runSnapshot(t, src)
	notices, stop := n.Watch()
	defer stop()
	<-notices // the read Watch asks for
	src.set(func(s *snapSource) { s.delay, s.state = 300*time.Millisecond, "exited" })
	time.Sleep(snapStale + 50*time.Millisecond)

	start := time.Now()
	if got := stateOf(t, n); got != "running" {
		t.Errorf("state %q, want the snapshot's running", got)
	}
	if took := time.Since(start); took > 150*time.Millisecond {
		t.Errorf("the read waited %v for the node", took)
	}
	deadline := time.After(2 * time.Second)
	for {
		select {
		case nt := <-notices:
			if len(nt.Changed) == 1 && nt.Changed[0] == "demo" {
				if got := stateOf(t, n); got != "exited" {
					t.Errorf("after the notice: state %q, want exited", got)
				}
				return
			}
		case <-deadline:
			t.Fatal("no notice of the change")
		}
	}
}

func TestSnapshotRun_Event_ReadsAgain(t *testing.T) {
	src := newSnapSource("running")
	n := runSnapshot(t, src)
	src.set(func(s *snapSource) { s.state = "exited" })
	src.ch <- controller.Event{Project: "demo", Message: "api moved"}
	eventually(t, "a read after the event", func() bool { return stateOf(t, n) == "exited" })
}

func TestSnapshotRead_TimesOut_KeepsLastStatus(t *testing.T) {
	src := newSnapSource("running")
	n := runSnapshot(t, src)
	src.set(func(s *snapSource) { s.fail = context.DeadlineExceeded })
	if changed := n.read(t.Context(), "demo"); changed {
		t.Error("a read that timed out changed the snapshot")
	}
	if got := stateOf(t, n); got != "running" {
		t.Errorf("state %q, want the last read's running", got)
	}
}

func TestSnapshotNotify_UnreadNotice_MergesChanges(t *testing.T) {
	n := NewSnapshot(newSnapSource("running"), time.Hour)
	ch, stop := n.Watch()
	defer stop()
	<-n.poke // Watch asks for a read; nothing runs the loop here
	n.notify([]string{"b"})
	n.notify([]string{"a"})
	nt := <-ch
	if len(nt.Changed) != 2 || nt.Changed[0] != "a" || nt.Changed[1] != "b" {
		t.Errorf("changed = %v, want [a b]", nt.Changed)
	}
}
