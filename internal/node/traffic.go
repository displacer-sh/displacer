package node

import (
	"context"
	"crypto/subtle"
	"errors"
	"net"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/wire"
)

// A stand-in tells the listener which workload called, since the
// connection it opens to the node comes from the stand-in itself: one
// line, engine.StandInTag, its secret and the caller's address, then the
// caller's bytes (see engine.StandInScript). The secret is what keeps the
// listener to its stand-in: on Linux it listens on the project network's
// gateway, which every container on the host (and a LAN host that routes
// to the bridge) can reach.
const (
	sourceTag    = engine.StandInTag
	headerWait   = 5 * time.Second
	membersEvery = 2 * time.Second // how often an unknown caller may trigger a new lookup
)

// edgeKey names one caller-to-service pair in a project.
type edgeKey struct{ project, source, target string }

// edgeCount is one source → target pair's counters.
type edgeCount struct {
	conns, out, in atomic.Uint64
	active         atomic.Int64
}

// trafficBook is what this node's proxies carried, and who is who on each
// project's network.
type trafficBook struct {
	mu      sync.Mutex
	edges   map[edgeKey]*edgeCount
	members map[string]members // by project
}

// members is who was who on a project's network when last looked up.
type members struct {
	at  time.Time
	svc map[string]string // IP → service
}

// edge is the counters for source calling target in project, made on
// first use.
func (b *trafficBook) edge(project, source, target string) *edgeCount {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.edges == nil {
		b.edges = map[edgeKey]*edgeCount{}
	}
	k := edgeKey{project, source, target}
	e := b.edges[k]
	if e == nil {
		e = &edgeCount{}
		b.edges[k] = e
	}
	return e
}

// forget drops what the book knows of project.
func (b *trafficBook) forget(project string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for k := range b.edges {
		if k.project == project {
			delete(b.edges, k)
		}
	}
	delete(b.members, project)
}

// Traffic is what this node's proxies for project carried, per source and
// target, since the node started (MTraffic).
func (r *Runtime) Traffic(project string) []wire.Traffic {
	b := &r.traffic
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []wire.Traffic{}
	for k, e := range b.edges {
		if k.project == project {
			out = append(out, wire.Traffic{Source: k.source, Target: k.target, Conns: e.conns.Load(),
				Active: e.active.Load(), BytesOut: e.out.Load(), BytesIn: e.in.Load()})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Source != out[j].Source {
			return out[i].Source < out[j].Source
		}
		return out[i].Target < out[j].Target
	})
	return out
}

// readSource reads the proxy container's line, checks its secret and names
// the calling service, or "" if it can't be told.
func (r *Runtime) readSource(c net.Conn, project, secret string) (string, error) {
	_ = c.SetReadDeadline(time.Now().Add(headerWait))
	defer func() { _ = c.SetReadDeadline(time.Time{}) }()
	line, err := readLine(c, 128)
	if err != nil {
		return "", err
	}
	rest, ok := strings.CutPrefix(line, sourceTag)
	if !ok {
		return "", errors.New("proxy sent no source line")
	}
	got, addr, _ := strings.Cut(rest, " ")
	if secret == "" || subtle.ConstantTimeCompare([]byte(got), []byte(secret)) != 1 {
		return "", errors.New("connection isn't from the proxy container (wrong secret)")
	}
	return r.serviceAt(project, addr), nil
}

// readLine reads up to '\n' a byte at a time, so nothing after it is consumed.
func readLine(c net.Conn, limit int) (string, error) {
	var buf []byte
	b := make([]byte, 1)
	for len(buf) < limit {
		if _, err := c.Read(b); err != nil {
			return "", err
		}
		if b[0] == '\n' {
			return string(buf), nil
		}
		buf = append(buf, b[0])
	}
	return "", errors.New("source line too long")
}

// serviceAt is the service holding ip on project's network on this node.
func (r *Runtime) serviceAt(project, ip string) string {
	b := &r.traffic
	b.mu.Lock()
	m := b.members[project]
	b.mu.Unlock()
	if svc, ok := m.svc[ip]; ok || time.Since(m.at) < membersEvery {
		return svc
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	labels, err := r.Engine.Members(ctx, r.netName(project))
	m = members{at: time.Now(), svc: map[string]string{}}
	if err != nil {
		r.opts.Log.Debug("proxy callers", "project", project, "err", err)
	}
	for addr, l := range labels {
		if l[LabelProject] == project && l[LabelRole] == "service" {
			m.svc[addr] = l[LabelService]
		}
	}
	b.mu.Lock()
	if b.members == nil {
		b.members = map[string]members{}
	}
	b.members[project] = m
	b.mu.Unlock()
	return m.svc[ip]
}

// countConn counts what passes through a proxied connection: reads are
// the caller's bytes, writes the answer.
type countConn struct {
	net.Conn
	e *edgeCount
}

// Read reads the caller's bytes and counts them as out.
func (c countConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.e.out.Add(uint64(n)) //nolint:gosec // n is never negative
	return n, err
}

// Write writes the answer and counts it as in.
func (c countConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	c.e.in.Add(uint64(n)) //nolint:gosec // n is never negative
	return n, err
}

// CloseWrite keeps half-closes working through the wrapper.
func (c countConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return nil
}
