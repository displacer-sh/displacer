package mesh

import (
	"context"
	"errors"
	"time"

	"displacer.sh/displacer/internal/tunnel"
)

// directRetry is how often a link that isn't direct, and has addresses to
// try, tries them again. A machine's address may answer again (it came
// back on the network), or the link may have learned a new one.
const directRetry = time.Minute

// errNoAddrs says a link has no address to dial.
var errNoAddrs = errors.New("no address to dial")

// connectDirect opens a session to the first of spec's addresses that
// answers with the node spec names, and records the address it reached
// (LinkInfo.Dialed). On failure it returns how each address failed.
//
// A session it adds beside a relayed or hole-punched one takes the new
// streams, and the old one closes once its streams finish (maintain), so
// nothing in flight is cut.
func (m *Mesh) connectDirect(ctx context.Context, spec LinkSpec) ([]Attempt, error) {
	if len(spec.Addrs) == 0 {
		return nil, errNoAddrs
	}
	cc := m.clientConfig(spec)
	var errs []error
	var as []Attempt
	for _, addr := range spec.Addrs {
		dctx, cancel := context.WithTimeout(ctx, dialTimeout)
		p, err := tunnel.DialTCP(dctx, addr, cc)
		cancel()
		if err == nil {
			err = m.adopt(ctx, p, spec, PathDirect, "", nil)
		}
		if err == nil {
			m.setDialed(spec.Name, addr)
			return nil, nil
		}
		errs = append(errs, err)
		as = append(as, Attempt{Addr: addr, Err: err.Error()})
	}
	return as, errors.Join(errs...)
}

// directDue says whether maintain should try spec's addresses again: the
// link's best session isn't direct, it has addresses, and it hasn't tried
// them for directRetry.
func (m *Mesh) directDue(name string, spec LinkSpec, best *session) bool {
	if best == nil || best.path == PathDirect || len(spec.Addrs) == 0 {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.links[name]
	if l == nil || time.Since(l.lastDirect) < directRetry {
		return false
	}
	l.lastDirect = time.Now()
	return true
}

// setDialed records the address a direct session to name was dialed at.
func (m *Mesh) setDialed(name, addr string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l := m.links[name]; l != nil {
		l.dialed = addr
		m.notifyLocked(l)
	}
}
