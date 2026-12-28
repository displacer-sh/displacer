package daemon

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"displacer.sh/displacer/internal/control"
	"displacer.sh/displacer/internal/device"
	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/pairing"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/version"
)

// The daemon holds this laptop's device (internal/device): its team, its
// certificate and, for a team of one, the control plane. The device
// reaches machines and control planes through the daemon's mesh.

// TeamDir is where the device keeps its team.
func TeamDir(configDir string) string { return filepath.Join(configDir, "team") }

// leftMarker, in the team directory, says the user left a team: the
// daemon then makes no team of one by itself, so they can join another.
const leftMarker = "left"

// ErrNoHub is the answer to reaching hub:NAME on a machine that hasn't
// joined a hub.
var ErrNoHub = errors.New("this machine hasn't joined a hub: `displacer hub join HOST:PORT TOKEN` first")

// openDevice opens the device. It runs before the mesh exists; what it
// is given reaches the mesh only once it does.
func (d *Daemon) openDevice(ctx context.Context) error {
	dev, err := device.Open(ctx, device.Options{Dir: TeamDir(d.cfg.Dir), Identity: d.identity, Name: d.nodeName,
		Log: d.log.With("part", "team"), Push: d.pushTo, Remote: d.controlCaller, DialMachine: d.dialMachine,
		Build: version.Version})
	if err != nil {
		return fmt.Errorf("team: %w", err)
	}
	d.dev = dev
	return nil
}

// pushTo calls method on the connected node whose certificate is fp.
func (d *Daemon) pushTo(ctx context.Context, fp, method string, params any) error {
	p, err := d.mesh.PeerByFingerprint(fp)
	if err != nil {
		return err
	}
	return p.Call(ctx, method, params, nil)
}

// controlCaller links to a control plane that runs elsewhere and returns
// the session to it.
func (d *Daemon) controlCaller(ctx context.Context, ref device.ControlRef) (control.Caller, error) {
	d.linkControl(ref)
	wctx, cancel := context.WithTimeout(ctx, d.cfg.Daemon.ConnectTimeout)
	defer cancel()
	return d.mesh.WaitPeer(wctx, ref.Name)
}

// linkControl adds a dialing link to a control plane, through the joined
// hub's relays when its address is hub:NAME.
func (d *Daemon) linkControl(ref device.ControlRef) {
	spec := mesh.LinkSpec{Name: ref.Name, Kind: device.ControlKind, Fingerprint: ref.Fingerprint, Dial: true}
	if strings.HasPrefix(ref.Addr, pairing.ViaHub) {
		spec.Relays = d.hubRelays()
	} else {
		spec.Addrs = []string{ref.Addr}
	}
	d.mesh.AddLink(spec)
}

// dialMachine reaches a machine waiting to join at hub:NAME through the
// joined hub, with its join code as the token and no credential. The link
// is a hub-like kind that doesn't dial or maintain itself, so the machine
// can't reach this laptop's services and linkAll leaves it alone; the
// normal team link replaces it once the machine is added.
func (d *Daemon) dialMachine(ctx context.Context, name, addr, code string) (*tunnel.Peer, error) {
	target := strings.TrimPrefix(addr, pairing.ViaHub)
	if target != name {
		return nil, fmt.Errorf("%s is waiting at hub:%s; add it under that name", addr, target)
	}
	h, joined, err := d.pairs.Hub()
	if err != nil || !joined {
		return nil, errors.Join(ErrNoHub, err)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if _, err := d.mesh.WaitPeer(ctx, h.Name); err != nil {
		return nil, fmt.Errorf("hub %s: %w", h.Name, err)
	}
	fp, err := d.mesh.ProbeVia(ctx, h.Name, name)
	if err != nil {
		return nil, fmt.Errorf("reach %s through the hub: %w", name, err)
	}
	return d.mesh.ConnectOnce(ctx, mesh.LinkSpec{Name: name, Kind: device.ControlKind, Fingerprint: fp, Token: code,
		Relays: []string{h.Name}})
}

// ErrNoControlFP refuses a control plane reached through the hub without
// the fingerprint to check it by.
var ErrNoControlFP = errors.New("a control plane reached through the hub needs --control-fp, " +
	"its certificate's fingerprint: the invite or `displacer control` prints it")

// ResolveControl finds the control plane at addr (host:port, or hub:NAME
// through the joined hub): its node name and certificate. fp, if given,
// must be the certificate it shows. Through the hub it must be given: the
// hub answers the probe, so a certificate it hands back proves nothing,
// and taking it would let a hostile hub pose as the team's control plane.
func (d *Daemon) ResolveControl(ctx context.Context, addr, fp string) (device.ControlRef, error) {
	if strings.HasPrefix(addr, pairing.ViaHub) && fp == "" {
		return device.ControlRef{Addr: addr}, ErrNoControlFP
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	ref := device.ControlRef{Addr: addr}
	if name, ok := strings.CutPrefix(addr, pairing.ViaHub); ok {
		h, joined, err := d.pairs.Hub()
		if err != nil || !joined {
			return ref, errors.Join(ErrNoHub, err)
		}
		if _, err := d.mesh.WaitPeer(ctx, h.Name); err != nil {
			return ref, fmt.Errorf("hub %s: %w", h.Name, err)
		}
		got, err := d.mesh.ProbeVia(ctx, h.Name, name)
		if err != nil {
			return ref, fmt.Errorf("reach %s through the hub: %w", name, err)
		}
		ref.Name, ref.Fingerprint = name, got
	} else {
		if _, _, err := net.SplitHostPort(addr); err != nil {
			ref.Addr = net.JoinHostPort(addr, "7444")
		}
		conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", ref.Addr)
		if err != nil {
			return ref, err
		}
		if ref.Fingerprint, err = tunnel.Probe(ctx, conn); err != nil {
			return ref, err
		}
		p, err := tunnel.DialTCP(ctx, ref.Addr, tunnel.ClientConfig{Identity: d.identity, Fingerprint: ref.Fingerprint, Node: d.nodeName})
		if err != nil {
			return ref, fmt.Errorf("control plane at %s: %w", ref.Addr, err)
		}
		ref.Name = p.Name
		_ = p.Close()
	}
	if fp != "" && fp != ref.Fingerprint {
		return ref, fmt.Errorf("the control plane at %s shows certificate %s, not %s", addr, short(ref.Fingerprint), short(fp))
	}
	return ref, nil
}

// short is a fingerprint cut to twelve characters, for messages.
func short(fp string) string {
	if len(fp) > 12 {
		return fp[:12] + "…"
	}
	return fp
}

// ensureTeam makes a team of one on first start: named "personal", its
// owner the identity in git's user.email. A user who left a team gets
// none until they create or join one, nor does one waiting to join.
func (d *Daemon) ensureTeam(ctx context.Context) {
	if _, joining := d.dev.PendingJoin(); d.dev.InTeam() || joining {
		return
	}
	if _, err := os.Stat(filepath.Join(TeamDir(d.cfg.Dir), leftMarker)); err == nil {
		return
	}
	email := gitConfig(ctx, "user.email")
	if email == "" {
		d.note("no team yet: run `displacer team create personal --identity YOUR_EMAIL` (git has no user.email to use)")
		return
	}
	err := d.dev.Create(ctx, device.CreateOptions{Name: "personal", Identity: email, PersonName: gitConfig(ctx, "user.name")})
	if err != nil {
		d.note("no team yet: %v; run `displacer team create personal --identity YOUR_EMAIL`", err)
		return
	}
	d.note("made your team of one, owned by %s", strings.ToLower(email))
}

// gitConfig is a git setting, "" if unset or git is missing.
func gitConfig(ctx context.Context, key string) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "config", "--get", key).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// linkTeam links to the team's machines and its control plane, and drops
// a control link the team no longer uses. A control plane the device is
// still waiting to join through stays linked until the join is approved,
// and so does a machine being added over the hub (see dialMachine).
func (d *Daemon) linkTeam() {
	if d.dev == nil {
		return
	}
	t, in := d.dev.Team()
	want := ""
	if in && !t.Control.Embedded {
		want = t.Control.Name
		d.linkControl(t.Control)
	} else if ref, ok := d.dev.Joining(); ok {
		want = ref.Name
	}
	for _, l := range d.mesh.Links() {
		if l.Kind != device.ControlKind || l.Name == want {
			continue
		}
		if spec, ok := d.mesh.Spec(l.Name); ok && !spec.Dial {
			continue
		}
		d.mesh.RemoveLink(l.Name)
	}
}

// refusalCheck is how often a down team machine's failures are read for a
// refused certificate.
const refusalCheck = time.Minute

// certRefused asks the device for a new certificate when a team machine
// keeps refusing the one it has, at most once a refusalCheck.
func (d *Daemon) certRefused(last *time.Time) {
	if d.dev == nil || time.Since(*last) < refusalCheck {
		return
	}
	ms, err := d.dev.Machines()
	if err != nil {
		return
	}
	team := map[string]bool{}
	for _, m := range ms {
		team[m.Name] = true
	}
	for _, l := range d.mesh.Links() {
		if !team[l.Name] || l.Connected {
			continue
		}
		for _, a := range l.Attempts {
			if refusedCert(a.Err) {
				*last = time.Now()
				d.dev.CertRefused()
				return
			}
		}
	}
}

// refusedCert reports whether a failed try to reach a team machine reads as
// it refusing this device's certificate. A device whose certificate has
// expired shows none, and the machine calls that unauthorized.
func refusedCert(err string) bool {
	return strings.Contains(err, "certificate") || strings.Contains(err, "credential") ||
		strings.Contains(err, "unauthorized")
}

// machineUp sends a team machine that just connected the team's log and
// the envelopes sealed to it.
func (d *Daemon) machineUp(name string) {
	if d.dev == nil {
		return
	}
	ctx, cancel := context.WithTimeout(d.ctx, time.Minute)
	defer cancel()
	d.dev.LinkUp(ctx, name)
}
