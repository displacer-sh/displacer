package pathsock

import (
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"displacer.sh/displacer/internal/wire"
)

func ap(s string) netip.AddrPort { return netip.MustParseAddrPort(s) }

func TestClassify_Answers_Kind(t *testing.T) {
	own := []netip.Addr{netip.MustParseAddr("10.0.0.5"), netip.MustParseAddr("192.0.2.9")}
	tests := []struct {
		name      string
		port      uint16
		mapped    []netip.AddrPort
		kind      string
		preserves bool
	}{
		{"no answer", 5000, nil, wire.NATUnknown, false},
		{"own address", 5000, []netip.AddrPort{ap("192.0.2.9:5000")}, wire.NATOpen, true},
		{"one answer, port kept", 5000, []netip.AddrPort{ap("203.0.113.1:5000")}, wire.NATUnsure, true},
		{"one answer, port changed", 5000, []netip.AddrPort{ap("203.0.113.1:6111")}, wire.NATUnsure, false},
		{"two answers, same", 5000, []netip.AddrPort{ap("203.0.113.1:6111"), ap("203.0.113.1:6111")}, wire.NATEasy, false},
		{"two answers, ports differ", 5000, []netip.AddrPort{ap("203.0.113.1:6111"), ap("203.0.113.1:7222")}, wire.NATHard, false},
		{"two answers, addresses differ", 5000, []netip.AddrPort{ap("203.0.113.1:5000"), ap("203.0.113.7:5000")}, wire.NATHard, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := classify(tt.port, own, tt.mapped)
			if got.Kind != tt.kind || got.Preserves != tt.preserves || got.Answered != len(tt.mapped) {
				t.Fatalf("got %+v, want kind %q preserves %v", got, tt.kind, tt.preserves)
			}
		})
	}
}

func TestPunchRole_NATs_Role(t *testing.T) {
	open := wire.NATInfo{Kind: wire.NATOpen}
	easy := wire.NATInfo{Kind: wire.NATEasy}
	keeps := wire.NATInfo{Kind: wire.NATUnsure, Preserves: true}
	changes := wire.NATInfo{Kind: wire.NATUnsure}
	hard := wire.NATInfo{Kind: wire.NATHard}
	unknown := wire.NATInfo{}
	tests := []struct {
		name        string
		local, peer wire.NATInfo
		want        int
	}{
		{"both easy", easy, easy, roleNone},
		{"hard against easy", hard, easy, roleHard},
		{"easy against hard", easy, hard, roleSpray},
		{"open against hard", open, hard, roleSpray},
		{"port kept against port changed", keeps, changes, roleSpray},
		{"port changed against port kept", changes, keeps, roleHard},
		{"hard against hard", hard, hard, roleNone},
		{"hard against port changed", hard, changes, roleNone},
		{"unknown", unknown, hard, roleNone},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := punchRole(tt.local, tt.peer); got != tt.want {
				t.Fatalf("got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestDecode_Packets_CheckedByKey(t *testing.T) {
	key := []byte("k1")
	pong := message{typ: typePong, tx: newTx(), seen: ap("203.0.113.1:4000")}
	ping := message{typ: typePing, tx: newTx()}
	tampered := encode(key, pong)
	tampered[len(tampered)-20] ^= 1
	tests := []struct {
		name string
		key  []byte
		b    []byte
		ok   bool
	}{
		{"ping", key, encode(key, ping), true},
		{"pong", key, encode(key, pong), true},
		{"other key", []byte("k2"), encode(key, ping), false},
		{"no key", nil, encode(key, ping), false},
		{"tampered", key, tampered, false},
		{"short", key, encode(key, ping)[:pingLen-1], false},
		{"QUIC", key, append([]byte{0x40}, make([]byte, 40)...), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := decode(tt.key, tt.b)
			if (err == nil) != tt.ok {
				t.Fatalf("decode: %v, want ok=%v", err, tt.ok)
			}
			if tt.ok && m.typ == typePong && m.seen != pong.seen {
				t.Fatalf("seen %v, want %v", m.seen, pong.seen)
			}
		})
	}
}

func TestChoose_PathsWithinNoise_StaysPut(t *testing.T) {
	now := time.Now()
	mk := func(addr string, rtt time.Duration) *endpoint {
		e := &endpoint{sock: &sock{}, addr: ap(addr), rtt: rtt, lastPong: now, pings: map[tx]time.Time{}}
		e.heard.Store(now.UnixNano())
		return e
	}
	tests := []struct {
		name      string
		activeRTT time.Duration
		otherRTT  time.Duration
		moves     bool
	}{
		{"LAN noise", 800 * time.Microsecond, 100 * time.Microsecond, false},
		{"much faster", 40 * time.Millisecond, 10 * time.Millisecond, true},
		{"a little faster", 40 * time.Millisecond, 35 * time.Millisecond, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &Conn{cfg: Config{Log: testLog(t)}}
			a, o := mk("192.0.2.1:1", tt.activeRTT), mk("192.0.2.2:1", tt.otherRTT)
			c.eps = []*endpoint{a, o}
			c.active.Store(a)
			c.chooseLocked(now)
			if moved := c.active.Load() == o; moved != tt.moves {
				t.Fatalf("moved %v, want %v", moved, tt.moves)
			}
		})
	}
}

func TestContainerIface_Names_Skipped(t *testing.T) {
	tests := []struct {
		name string
		want bool
	}{
		{"eth0", false}, {"en0", false}, {"wlan0", false}, {"utun3", false}, {"tailscale0", false},
		{"docker0", true}, {"br-3f2a9c", true}, {"veth12ab", true}, {"cni0", true},
		{"flannel.1", true}, {"cali1234", true}, {"cilium_host", true}, {"virbr0", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := containerIface(tt.name); got != tt.want {
				t.Fatalf("containerIface(%q) = %v, want %v", tt.name, got, tt.want)
			}
		})
	}
}

// addrsNet is a Network whose addresses a test sets.
type addrsNet struct {
	Network
	addrs []netip.Addr
}

func (n *addrsNet) Addrs() ([]netip.Addr, error) { return n.addrs, nil }

func TestNetworkChanged_Addresses_Change(t *testing.T) {
	a, b, ll := netip.MustParseAddr("192.168.1.5"), netip.MustParseAddr("172.20.0.1"), netip.MustParseAddr("fe80::1")
	tests := []struct {
		name     string
		was, now []netip.Addr
		want     addrsChange
	}{
		{"same", []netip.Addr{a}, []netip.Addr{a}, addrsSame},
		{"same, other order", []netip.Addr{a, b}, []netip.Addr{b, a}, addrsSame},
		{"one added", []netip.Addr{a}, []netip.Addr{a, b}, addrsGained},
		{"link-local added", []netip.Addr{a}, []netip.Addr{a, ll}, addrsSame},
		{"one gone", []netip.Addr{a, b}, []netip.Addr{a}, addrsLost},
		{"swapped", []netip.Addr{a}, []netip.Addr{b}, addrsLost},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := &addrsNet{addrs: tt.was}
			c := &Conn{cfg: Config{Net: n}}
			c.addrs, _ = c.hostAddrs()
			n.addrs = tt.now
			if got := c.networkChanged(); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// The mesh holds its own lock while it asks a Conn about its paths, and
// takes the same lock in its STUN callback. A Conn must never call a
// callback with its own lock held, or the two deadlock.
func TestCheckNAT_CallbackAsksConn_NoDeadlock(t *testing.T) {
	w := newWorld()
	h := w.host("192.0.2.30", "", perSocket)
	var c atomic.Pointer[Conn]
	asked := make(chan struct{}, 8)
	cfg := Config{Net: h, Log: testLog(t), STUN: func() []netip.AddrPort {
		if cc := c.Load(); cc != nil {
			_ = cc.PeerInfo()
			_ = cc.Info()
			asked <- struct{}{}
		}
		return nil
	}}
	conn, err := New(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	c.Store(conn)
	done := make(chan struct{})
	go func() { conn.checkNAT(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("checkNAT deadlocked with a STUN callback that asks the Conn")
	}
	if len(asked) == 0 {
		t.Fatal("the STUN callback wasn't called")
	}
}
