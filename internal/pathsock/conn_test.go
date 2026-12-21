package pathsock

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/netip"
	"testing"
	"time"
)

func testLog(t *testing.T) *slog.Logger {
	if testing.Verbose() {
		return slog.New(slog.NewTextHandler(testWriter{t}, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	return slog.New(slog.DiscardHandler)
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(b []byte) (int, error) {
	w.t.Log(string(bytes.TrimSpace(b)))
	return len(b), nil
}

// exchange sends n datagrams each way and fails unless every one arrives
// in time (a path change in between may lose a few, which QUIC would
// resend; here it would be a test failure, so callers send when the path
// is settled).
func exchange(t *testing.T, a, b *Conn, n int) {
	t.Helper()
	for i := range n {
		msg := []byte(fmt.Sprintf("datagram %d", i))
		for _, d := range [][2]*Conn{{a, b}, {b, a}} {
			if _, err := d[0].WriteTo(msg, PeerAddr); err != nil {
				t.Fatal(err)
			}
			_ = d[1].SetReadDeadline(time.Now().Add(2 * time.Second))
			buf := make([]byte, 1500)
			k, _, err := d[1].ReadFrom(buf)
			if err != nil || !bytes.Equal(buf[:k], msg) {
				t.Fatalf("datagram %d: got %q, %v", i, buf[:k], err)
			}
		}
	}
}

// waitDirect waits until c's path is direct (or not, when want is false).
func waitDirect(t *testing.T, c *Conn, want bool, within time.Duration) Path {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if p := c.Path(); p.Direct == want {
			return p
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("path never became direct=%v within %v: %+v", want, within, c.Path())
	return Path{}
}

func TestConn_RelayOnly_CarriesDatagrams(t *testing.T) {
	w := newWorld()
	a := w.host("10.0.0.1", "203.0.113.1", perDest)
	b := w.host("10.0.1.1", "203.0.113.2", perDest)
	ca, cb := pair(t, a, b)
	exchange(t, ca, cb, 50)
	if ca.Path().Direct || cb.Path().Direct {
		t.Fatal("no direct path should exist without STUN or candidates that work")
	}
}

func TestConn_Paths(t *testing.T) {
	tests := []struct {
		name       string
		a, b       mapping
		aNAT, bNAT bool
		direct     bool
		manyPorts  bool
		within     time.Duration
	}{
		{"public and public", perSocket, perSocket, false, false, true, false, 5 * time.Second},
		{"easy NAT and public", perSocket, perSocket, true, false, true, false, 5 * time.Second},
		{"easy NAT and easy NAT", perSocket, perSocket, true, true, true, false, 5 * time.Second},
		{"hard NAT and public", perDest, perSocket, true, false, true, false, 5 * time.Second},
		{"hard NAT and easy NAT", perDest, perSocket, true, true, true, true, 30 * time.Second},
		{"hard NAT and hard NAT", perDest, perDest, true, true, false, false, 6 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			srv := w.stunServer(t, "198.51.100.1", 3478)
			nat := func(on bool, ip string) string {
				if on {
					return ip
				}
				return ""
			}
			a := w.host(map[bool]string{true: "10.0.0.1", false: "192.0.2.10"}[tt.aNAT], nat(tt.aNAT, "203.0.113.1"), tt.a)
			b := w.host(map[bool]string{true: "10.0.1.1", false: "192.0.2.20"}[tt.bNAT], nat(tt.bNAT, "203.0.113.2"), tt.b)
			ca, cb := pair(t, a, b, srv)
			if !tt.direct {
				time.Sleep(tt.within)
				if ca.Path().Direct || cb.Path().Direct {
					t.Fatalf("expected the relay, got %+v / %+v", ca.Path(), cb.Path())
				}
				exchange(t, ca, cb, 20)
				return
			}
			pa := waitDirect(t, ca, true, tt.within)
			waitDirect(t, cb, true, tt.within)
			if tt.manyPorts && !pa.ManyPorts && !cb.Path().ManyPorts {
				t.Fatalf("expected many-ports punching to find the path: %+v / %+v", pa, cb.Path())
			}
			time.Sleep(300 * time.Millisecond) // both ends settled on their path
			exchange(t, ca, cb, 20)
		})
	}
}

func TestConn_DirectPathCut_FallsBackToRelayAndBack(t *testing.T) {
	w := newWorld()
	srv := w.stunServer(t, "198.51.100.1", 3478)
	a := w.host("10.0.0.1", "203.0.113.1", perSocket)
	b := w.host("192.0.2.20", "", perSocket)
	ca, cb := pair(t, a, b, srv)
	waitDirect(t, ca, true, 5*time.Second)
	waitDirect(t, cb, true, 5*time.Second)

	w.setDrop(func(src, dst netip.AddrPort) bool { return src.Addr() != srv.Addr() && dst.Addr() != srv.Addr() })
	waitDirect(t, ca, false, 4*time.Second)
	waitDirect(t, cb, false, 4*time.Second)
	exchange(t, ca, cb, 20)

	w.setDrop(nil)
	waitDirect(t, ca, true, 20*time.Second)
	waitDirect(t, cb, true, 20*time.Second)
	time.Sleep(300 * time.Millisecond)
	exchange(t, ca, cb, 20)
}

func TestConn_NATRebinds_PathFollows(t *testing.T) {
	w := newWorld()
	srv := w.stunServer(t, "198.51.100.1", 3478)
	a := w.host("10.0.0.1", "203.0.113.1", perSocket)
	a.nat.preserve = false
	b := w.host("192.0.2.20", "", perSocket)
	ca, cb := pair(t, a, b, srv)
	before := waitDirect(t, cb, true, 5*time.Second)
	a.nat.rebind(w)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if p := cb.Path(); p.Direct && p.Remote != before.Remote {
			time.Sleep(300 * time.Millisecond)
			exchange(t, ca, cb, 20)
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("path didn't follow the rebinding: was %v, now %+v", before.Remote, cb.Path())
}

// An easy NAT that doesn't keep ports looks like a hard one to a single
// STUN server. Asking two tells them apart, so many-ports punching runs.
func TestConn_HardNATAndPortChangingEasyNAT_TwoSTUNServers_FindsPath(t *testing.T) {
	w := newWorld()
	s1 := w.stunServer(t, "198.51.100.1", 3478)
	s2 := w.stunServer(t, "198.51.100.2", 3478)
	a := w.host("10.0.0.1", "203.0.113.1", perDest)
	b := w.host("10.0.1.1", "203.0.113.2", perSocket)
	b.nat.preserve = false
	ca, cb := pair(t, a, b, s1, s2)
	p := waitDirect(t, ca, true, 30*time.Second)
	q := waitDirect(t, cb, true, 30*time.Second)
	// The easy end's spray can hit the hard end's own socket as well as its
	// many-ports helpers (one more port among them), so the path may be on
	// either. Many-ports punching found it either way: the hard end's
	// helper, or the easy end's spray.
	if !p.ManyPorts && !q.ManyPorts {
		t.Fatalf("expected many-ports punching to find the path: %+v / %+v", p, q)
	}
	time.Sleep(300 * time.Millisecond)
	exchange(t, ca, cb, 20)
}
