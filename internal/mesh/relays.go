package mesh

import (
	"net"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"displacer.sh/displacer/internal/wire"
)

// RelayInfo is one stream this node relays now: a session between two
// other nodes, carried as ciphertext. BytesOut went From to To and BytesIn
// the other way since the stream began. A hole-punched link keeps a
// relayed session as a standby, so a relay that carries little may be
// one of those.
type RelayInfo struct {
	From     string    `json:"from"`
	To       string    `json:"to"`
	Since    time.Time `json:"since"`
	BytesOut uint64    `json:"bytesOut"`
	BytesIn  uint64    `json:"bytesIn"`
}

// relays are the streams a node relays now. Their own lock keeps
// relaying off Mesh.mu.
type relays struct {
	mu  sync.Mutex
	set map[*relayed]struct{}
}

// relayed is one relayed stream's ends and counters.
type relayed struct {
	from, to string
	since    time.Time
	out, in  atomic.Uint64
}

// add records a stream relayed from one node to another until remove.
func (rs *relays) add(from, to string) *relayed {
	r := &relayed{from: from, to: to, since: time.Now()}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.set == nil {
		rs.set = map[*relayed]struct{}{}
	}
	rs.set[r] = struct{}{}
	return r
}

// remove forgets a stream that ended.
func (rs *relays) remove(r *relayed) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	delete(rs.set, r)
}

// count wraps c so the bytes read from it are added to n. It keeps c's
// half-close, which tunnel.Pipe relies on.
func (r *relayed) count(c net.Conn, n *atomic.Uint64) net.Conn {
	cc := countConn{Conn: c, n: n}
	if _, ok := c.(closeWriter); ok {
		return countConnCW{cc}
	}
	return cc
}

// closeWriter is a stream that can half-close.
type closeWriter interface{ CloseWrite() error }

// countConn counts the bytes read from a connection.
type countConn struct {
	net.Conn
	n *atomic.Uint64
}

func (c countConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	c.n.Add(uint64(n))
	return n, err
}

// countConnCW is a countConn over a connection that can half-close.
type countConnCW struct{ countConn }

func (c countConnCW) CloseWrite() error { return c.Conn.(closeWriter).CloseWrite() }

// Relays lists the streams this node relays now, oldest first. Only hubs
// and laptops relay.
func (m *Mesh) Relays() []RelayInfo {
	m.relays.mu.Lock()
	out := make([]RelayInfo, 0, len(m.relays.set))
	for r := range m.relays.set {
		out = append(out, RelayInfo{From: r.from, To: r.to, Since: r.since, BytesOut: r.out.Load(), BytesIn: r.in.Load()})
	}
	m.relays.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Since.Equal(out[j].Since) {
			return out[i].Since.Before(out[j].Since)
		}
		return out[i].From+"|"+out[i].To < out[j].From+"|"+out[j].To
	})
	return out
}

// Connected is a node with a session to this one now, by its best
// session.
type Connected struct {
	Name        string       `json:"name"`
	Kind        string       `json:"kind"`
	Fingerprint string       `json:"fingerprint"`
	Path        Path         `json:"path"`
	Since       time.Time    `json:"since"` // when its best session came up
	Version     wire.Version `json:"version,omitzero"`
}

// ConnectedNodes lists the nodes connected to this one now, sorted by
// name.
func (m *Mesh) ConnectedNodes() []Connected {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Connected{}
	for _, l := range m.links {
		if len(l.sessions) == 0 {
			continue
		}
		s := l.sessions[0]
		out = append(out, Connected{Name: l.spec.Name, Kind: l.spec.Kind, Fingerprint: s.peer.Fingerprint,
			Path: s.path, Since: s.since, Version: s.peer.Version})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
