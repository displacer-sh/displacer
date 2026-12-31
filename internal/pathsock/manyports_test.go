package pathsock

import (
	"net/netip"
	"testing"
	"time"
)

// openHelper opens a many-ports helper socket on the hard end c, behind
// host h's NAT, with both NATs open between it and easy's main socket. It
// returns the socket, the easy end's address and the helper's outside one.
func openHelper(t *testing.T, w *simWorld, c *Conn, h *simHost, easy *Conn, easyHost *simHost) (s *sock, target, outside netip.AddrPort) {
	t.Helper()
	main := easy.main[0]
	target = netip.AddrPortFrom(easyHost.nat.public, netip.MustParseAddrPort(main.pc.LocalAddr().String()).Port())
	pc, err := h.ListenUDP("udp4", netip.AddrPort{})
	if err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	s = c.startSock(pc, false, true)
	c.helpers = append(c.helpers, s)
	c.mu.Unlock()
	// A ping under another key opens a NAT and is ignored by who gets it.
	opener := encode([]byte("another key"), message{typ: typePing, tx: newTx()})
	_, _ = pc.WriteToUDPAddrPort(opener, target)
	w.mu.Lock()
	port := h.nat.out[[2]netip.AddrPort{netip.MustParseAddrPort(pc.LocalAddr().String()), target}]
	w.mu.Unlock()
	outside = netip.AddrPortFrom(h.nat.public, port)
	_, _ = main.pc.WriteToUDPAddrPort(opener, outside)
	return s, target, outside
}

// Many-ports punching can find two paths at once, and each end may take a
// different one. The hard end keeps the socket the other end sends to, so
// nothing is lost, and closes the ones nothing came through.
func TestConn_ManyPortsFindsTwoPaths_EndsPickDifferentOnes_BothCarry(t *testing.T) {
	w := newWorld()
	a := w.host("10.0.0.1", "203.0.113.1", perDest)
	b := w.host("10.0.1.1", "203.0.113.2", perSocket)
	hard, easy := pair(t, a, b)
	s1, target, out1 := openHelper(t, w, hard, a, easy, b)
	s2, _, _ := openHelper(t, w, hard, a, easy, b)
	unheard, _, _ := openHelper(t, w, hard, a, easy, b)

	// The easy end finds the first helper and takes that path.
	easy.mu.Lock()
	e1 := easy.ensureLocked(easy.main[0], out1, true)
	e1.heard.Store(time.Now().UnixNano()) // so the loop doesn't forget it before it answers
	easy.pingLocked(e1, time.Now())
	easy.mu.Unlock()
	if p := waitDirect(t, easy, true, 2*time.Second); p.Remote != out1 {
		t.Fatalf("the easy end is on %v, want %v", p.Remote, out1)
	}

	// The hard end finds the second and takes that one.
	hard.mu.Lock()
	e2 := hard.ensureLocked(s2, target, true)
	e2.heard.Store(time.Now().UnixNano()) // so the loop doesn't forget it before it answers
	hard.pingLocked(e2, time.Now())
	hard.mu.Unlock()
	waitFor(t, "the second helper's path to answer", func() bool {
		hard.mu.Lock()
		defer hard.mu.Unlock()
		return e2.up(time.Now())
	})
	hard.mu.Lock()
	hard.active.Store(e2)
	hard.punch.role = roleHard
	hard.endPunchLocked(time.Now())
	hard.mu.Unlock()

	if !isOpen(w, s1) || !isOpen(w, s2) {
		t.Fatalf("a socket in use was closed: the easy end's open %v, the hard end's open %v", isOpen(w, s1), isOpen(w, s2))
	}
	if isOpen(w, unheard) {
		t.Fatal("a helper nothing came through should be closed")
	}
	exchange(t, hard, easy, 20)
	if p := easy.Path(); p.Remote != out1 {
		t.Fatalf("the easy end moved to %v; the test needs it on %v", p.Remote, out1)
	}
}

// A helper kept for the other end closes once nothing has come through it
// for as long as a learned address is remembered.
func TestConn_KeptHelper_LongUnheard_Closes(t *testing.T) {
	w := newWorld()
	a := w.host("10.0.0.1", "203.0.113.1", perDest)
	b := w.host("10.0.1.1", "203.0.113.2", perSocket)
	hard, easy := pair(t, a, b)
	s, target, _ := openHelper(t, w, hard, a, easy, b)
	now := time.Now()
	hard.mu.Lock()
	e := hard.ensureLocked(s, target, true)
	e.heard.Store(now.UnixNano())
	hard.dropHelpersLocked(now)
	hard.mu.Unlock()
	if !isOpen(w, s) {
		t.Fatal("a helper just heard from should stay open")
	}
	hard.mu.Lock()
	hard.dropHelpersLocked(now.Add(2 * forgetAfter))
	left := len(hard.helpers)
	hard.mu.Unlock()
	if isOpen(w, s) || left != 0 {
		t.Fatalf("a helper long unheard should close: open %v, %d left", isOpen(w, s), left)
	}
}

// isOpen reports whether a simulated socket is still open.
func isOpen(w *simWorld, s *sock) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.conns[netip.MustParseAddrPort(s.pc.LocalAddr().String())] != nil
}

// waitFor waits up to two seconds for ok.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}
