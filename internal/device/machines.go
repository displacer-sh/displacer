package device

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"time"

	"displacer.sh/displacer/internal/pairing"
	"displacer.sh/displacer/internal/statefile"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// MachineInfo is a team machine and where this device reaches it.
type MachineInfo struct {
	// Name is the machine's name in the team.
	Name string `json:"name"`
	// Tags are the machine's tags, which environments and policy match.
	Tags []string `json:"tags"`
	// TLS is the fingerprint of the machine's TLS certificate.
	TLS string `json:"tls"`
	// Key is the ID of the machine's trust key.
	Key string `json:"key"`
	// Addr is where it listens, from machines.json: host:port, or hub:NAME
	// or "" to reach it through the hub.
	Addr string `json:"addr,omitempty"`
}

// Machines lists the team's machines with the addresses this device has
// for them.
func (d *Device) Machines() ([]MachineInfo, error) {
	st, err := d.State()
	if err != nil {
		return nil, err
	}
	addrs, err := d.addrs()
	if err != nil {
		return nil, err
	}
	out := []MachineInfo{}
	for _, m := range st.Machines() {
		addr, ok := addrs[m.Name]
		if !ok {
			addr = m.Addr // where the admin who added it reached it
		}
		out = append(out, MachineInfo{Name: m.Name, Tags: m.Tags, TLS: m.TLS, Key: m.Key.ID(), Addr: addr})
	}
	return out, nil
}

// addrs reads machines.json: addresses by machine name.
func (d *Device) addrs() (map[string]string, error) {
	m := map[string]string{}
	if _, err := statefile.StringMapV1.Load(d.path(machinesFile), &m); err != nil {
		return nil, err
	}
	return m, nil
}

// setAddr saves (or, with "", forgets) a machine's address.
func (d *Device) setAddr(name, addr string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	m, err := d.addrs()
	if err != nil {
		return err
	}
	if addr == "" {
		delete(m, name)
	} else {
		m[name] = addr
	}
	if err := os.MkdirAll(d.o.Dir, 0o700); err != nil {
		return err
	}
	return statefile.StringMapV1.Save(d.path(machinesFile), m, 0o600)
}

// SetMachineAddr sets where a current team machine listens: HOST[:PORT]
// (7443 by default) or hub:NAME. A machine that joined through the control
// plane has no address until this is set.
func (d *Device) SetMachineAddr(name, addr string) error {
	st, err := d.State()
	if err != nil {
		return err
	}
	if _, ok := st.Machine(name); !ok {
		return fmt.Errorf("%s isn't a machine of the team", name)
	}
	if addr == "" {
		return errors.New("no address")
	}
	if !strings.HasPrefix(addr, "hub:") {
		if _, _, err := net.SplitHostPort(addr); err != nil {
			addr = net.JoinHostPort(addr, "7443")
		}
	}
	return d.setAddr(name, addr)
}

// offerTTL is how long a machine's offer waits for the admin to confirm.
const offerTTL = 10 * time.Minute

// offer is a machine that showed its key over the session that proved
// its one-time join code. The key itself proves nothing until the admin
// compares the six words.
type offer struct {
	peer    *tunnel.Peer
	offer   wire.EnrollOffer
	addr    string
	expires time.Time
}

// OfferMachine connects to a machine that isn't in a team, proving its
// one-time join code, and asks for its key (enroll.offer). The admin
// compares the returned six words with the machine's before
// [Device.ConfirmMachine] enrolls it. Admins only.
//
// addr is HOST[:PORT] (port 7443 by default) or hub:NAME. A machine at
// hub:NAME is reached through Options.DialMachine, and the daemon's mesh
// serves that session. A machine reached directly gets a session this
// device serves, which answers only ctl.sync. The offer lasts offerTTL;
// a new offer for the same name replaces it.
func (d *Device) OfferMachine(ctx context.Context, name, addr, code string) (wire.EnrollOffer, error) {
	if _, err := d.adminKey(); err != nil {
		return wire.EnrollOffer{}, err
	}
	st, _ := d.State()
	if _, ok := st.Machine(name); ok {
		return wire.EnrollOffer{}, fmt.Errorf("machine %s is already in the team", name)
	}
	if !trust.ValidMachineName(name) {
		return wire.EnrollOffer{}, fmt.Errorf("machine name %q is not valid", name)
	}
	viaHub := strings.HasPrefix(addr, "hub:")
	var p *tunnel.Peer
	var err error
	switch {
	case viaHub && d.o.DialMachine == nil:
		return wire.EnrollOffer{}, errors.New("this device can't reach machines through a hub")
	case viaHub:
		p, err = d.o.DialMachine(ctx, name, addr, code)
	default:
		if _, _, serr := net.SplitHostPort(addr); serr != nil {
			addr = net.JoinHostPort(addr, "7443")
		}
		p, err = d.dialWithCode(ctx, addr, code)
	}
	if err != nil {
		return wire.EnrollOffer{}, err
	}
	of, err := checkOffer(ctx, p, name)
	if err != nil {
		_ = p.Close()
		return wire.EnrollOffer{}, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ctx.Err() != nil || (!viaHub && !d.goTrackedLocked(func() { p.Serve(d.offerHandler) })) {
		_ = p.Close()
		return wire.EnrollOffer{}, errClosed
	}
	if old := d.offers[name]; old != nil {
		_ = old.peer.Close()
	}
	d.offers[name] = &offer{peer: p, offer: of, addr: addr, expires: d.o.Now().Add(offerTTL)}
	return of, nil
}

// dialWithCode opens a session to addr, pinning the certificate it shows
// and presenting code as the token.
func (d *Device) dialWithCode(ctx context.Context, addr, code string) (*tunnel.Peer, error) {
	dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(dctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	fp, err := tunnel.Probe(dctx, conn)
	if err != nil {
		return nil, err
	}
	p, err := tunnel.DialTCP(dctx, addr, tunnel.ClientConfig{Identity: d.o.Identity, Fingerprint: fp, Token: code, Node: d.o.Name})
	if err != nil {
		return nil, fmt.Errorf("%s refused the code: %w", addr, err)
	}
	return p, nil
}

// checkOffer asks p for its offer and checks it is the machine this
// session reached: its name and TLS certificate. Words are computed here.
func checkOffer(ctx context.Context, p *tunnel.Peer, name string) (wire.EnrollOffer, error) {
	if p.Name != name {
		return wire.EnrollOffer{}, fmt.Errorf("that machine calls itself %q; add it under that name", p.Name)
	}
	var of wire.EnrollOffer
	if err := p.Call(ctx, wire.MEnrollOffer, struct{}{}, &of); err != nil {
		return of, fmt.Errorf("ask %s for its key: %w", name, err)
	}
	if of.Name != name || of.TLS != p.Fingerprint {
		return of, fmt.Errorf("%s offered another name or TLS certificate than it connected with", name)
	}
	if err := of.Key.Validate(); err != nil {
		return of, fmt.Errorf("%s offered a bad key: %w", name, err)
	}
	of.Words = trust.Words(of.Key)
	return of, nil
}

// offerHandler answers a machine being added: it may sync the log to
// fill a gap, and nothing else.
func (d *Device) offerHandler(p *tunnel.Peer, h wire.Header, c net.Conn) {
	defer func() { _ = c.Close() }()
	if h.Op != wire.OpRPC || h.Method != wire.MCtlSync {
		tunnel.Reply(c, nil, fmt.Errorf("%s may not %s here", p.Name, h.Op))
		return
	}
	var in wire.CtlSyncParams
	l, err := d.teamLog()
	if err == nil {
		err = strict(h.Params, &in)
	}
	if err != nil {
		tunnel.Reply(c, nil, err)
		return
	}
	tunnel.Reply(c, wire.CtlRecords{Team: l.Team(), Records: l.Since(in.After, syncBatch)}, nil)
}

// takeOffer removes and returns a machine's offer, if it is still good.
func (d *Device) takeOffer(name string) (*offer, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	of := d.offers[name]
	delete(d.offers, name)
	if of == nil || d.o.Now().After(of.expires) {
		if of != nil {
			_ = of.peer.Close()
		}
		return nil, fmt.Errorf("no offer from %s is waiting; `displacer machine add` again", name)
	}
	return of, nil
}

// CancelMachine drops a machine's offer and closes its session. It does
// nothing when there's none.
func (d *Device) CancelMachine(name string) {
	if of, err := d.takeOffer(name); err == nil {
		_ = of.peer.Close()
	}
}

// ConfirmMachine enrolls a machine that offered itself: it signs
// machine.add for its key and certificate with tags, appends it, sends the
// machine the whole log over the session that proved its code, and saves
// its address. The offer is used up either way. When only sending the log
// fails, the machine is in the team all the same and gets the log once a
// link to it comes up.
func (d *Device) ConfirmMachine(ctx context.Context, name string, tags []string) (MachineInfo, error) {
	of, err := d.takeOffer(name)
	if err != nil {
		return MachineInfo{}, err
	}
	defer func() { _ = of.peer.Close() }()
	if tags == nil {
		tags = []string{}
	}
	body := trust.MachineAddBody{Name: name, Key: of.offer.Key, TLS: of.offer.TLS, Tags: slices.Sorted(slices.Values(tags))}
	if !strings.HasPrefix(of.addr, pairing.ViaHub) && of.addr != "" {
		body.Optional = &trust.MachineAddOptional{Addr: of.addr}
	}
	if _, err := d.adminRecord(ctx, trust.KindMachineAdd, body); err != nil {
		return MachineInfo{}, err
	}
	if err := d.setAddr(name, of.addr); err != nil {
		return MachineInfo{}, err
	}
	l, _ := d.teamLog()
	for after := uint64(0); ; {
		recs := l.Since(after, syncBatch)
		if len(recs) == 0 {
			break
		}
		if err := of.peer.Call(ctx, wire.MCtlRecords, wire.CtlRecords{Team: l.Team(), Records: recs}, nil); err != nil {
			return MachineInfo{}, fmt.Errorf("%s is in the team, but didn't take its log: %w", name, err)
		}
		after = recs[len(recs)-1].Seq
	}
	mi := MachineInfo{Name: name, Tags: body.Tags, TLS: body.TLS, Key: body.Key.ID(), Addr: of.addr}
	return mi, d.afterAdding(ctx, name+" is in the team")
}

// TagMachine replaces a machine's tags. Admins only.
func (d *Device) TagMachine(ctx context.Context, name string, tags []string) error {
	if tags == nil {
		tags = []string{}
	}
	if _, err := d.adminRecord(ctx, trust.KindMachineTags, trust.MachineTagsBody{Name: name, Tags: slices.Sorted(slices.Values(tags))}); err != nil {
		return err
	}
	return d.afterAdding(ctx, name+" is tagged")
}

// RemoveMachine removes a machine from the team, forgets its address and
// re-seals the environments that were sealed to it. Admins only. An error
// after the removal record is appended says the machine is removed.
func (d *Device) RemoveMachine(ctx context.Context, name string) error {
	if _, err := d.adminRecord(ctx, trust.KindMachineRemove, trust.MachineRemoveBody{Name: name}); err != nil {
		return err
	}
	if err := d.setAddr(name, ""); err != nil {
		return err
	}
	return d.afterRemoval(ctx, name)
}
