package node

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"displacer.sh/displacer/internal/wire"
)

// fakeSession is a session that records being closed.
type fakeSession struct {
	done   chan struct{}
	closed bool
}

func newFakeSession() *fakeSession { return &fakeSession{done: make(chan struct{})} }

func (s *fakeSession) Close() error {
	if !s.closed {
		s.closed = true
		close(s.done)
	}
	return nil
}

func (s *fakeSession) Done() <-chan struct{} { return s.done }

// closedSoon reports whether c's other end is closed: a read fails at once.
func closedSoon(c net.Conn) bool {
	_ = c.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	_, err := c.Read(make([]byte, 1))
	return err == io.EOF || err == io.ErrClosedPipe
}

func TestStreamBook_Cut_ClosesOnlyTheMatchingSessions(t *testing.T) {
	type sess struct {
		device, owner string
		wantCut       bool
	}
	tests := []struct {
		name     string
		sessions []sess
		match    func(*sessionStreams) bool
		want     int
	}{
		{"one device", []sess{{"fp1", alice, true}, {"fp2", alice, false}, {"fp3", bob, false}},
			func(s *sessionStreams) bool { return s.device == "fp1" }, 1},
		{"one person, every device", []sess{{"fp1", alice, true}, {"fp2", alice, true}, {"fp3", bob, false}},
			func(s *sessionStreams) bool { return s.owner == alice }, 2},
		{"nobody", []sess{{"fp1", alice, false}}, func(s *sessionStreams) bool { return s.device == "fp9" }, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var b streamBook
			var fs []*fakeSession
			var far []net.Conn
			var ctxs []context.Context
			for _, s := range tt.sessions {
				f := newFakeSession()
				near, other := net.Pipe()
				ctx, cancel := context.WithCancel(context.Background())
				t.Cleanup(cancel)
				b.add(f, s.device, s.owner, near, cancel)
				fs, far, ctxs = append(fs, f), append(far, other), append(ctxs, ctx)
			}
			if n := b.cut(tt.match); n != tt.want {
				t.Errorf("cut %d streams, want %d", n, tt.want)
			}
			for i, s := range tt.sessions {
				if fs[i].closed != s.wantCut || (ctxs[i].Err() != nil) != s.wantCut || closedSoon(far[i]) != s.wantCut {
					t.Errorf("%s/%s: session closed %v, work cancelled %v; want %v", s.device, s.owner, fs[i].closed, ctxs[i].Err() != nil, s.wantCut)
				}
			}
		})
	}
}

func TestStreamBook_EndedSession_Forgotten(t *testing.T) {
	var b streamBook
	ended := newFakeSession()
	a, _ := net.Pipe()
	done := b.add(ended, "fp1", alice, a, func() {})
	done()
	_ = ended.Close()
	c, _ := net.Pipe()
	b.add(newFakeSession(), "fp2", bob, c, func() {})
	if len(b.sessions) != 1 {
		t.Errorf("%d sessions kept, want only the live one", len(b.sessions))
	}
}

func TestDisconnect_Device_OthersKeepTheirSessions(t *testing.T) {
	_, d := newFakeDocker(t)
	r := New(d, "box", nil, Options{Owned: true})
	lost, lostFP := link(t, r)
	kept, _ := link(t, r)
	ctx := context.Background()
	for _, dev := range []interface {
		Call(context.Context, string, any, any) error
	}{lost, kept} {
		if err := dev.Call(ctx, wire.MStatus, wire.Ref{Project: "demo"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	r.Disconnect(lostFP)
	select {
	case <-lost.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the lost device's session stays")
	}
	if err := kept.Call(ctx, wire.MStatus, wire.Ref{Project: "demo"}, nil); err != nil {
		t.Errorf("the other device was cut off too: %v", err)
	}
}
