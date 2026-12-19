package daemon

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"displacer.sh/displacer/internal/device"
	"displacer.sh/displacer/internal/pairing"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// A hub pass is how an invite brings a teammate's laptop onto the team's
// hub: the inviter's daemon asks its hub for an open one-time token
// (wire.FeatHubOpenTokens), and the joiner's daemon joins the hub with it
// before it asks the control plane to let it in. The pass names the hub's
// certificate, so the joiner checks the hub rather than trusting the
// first answer.

// HubPass is a pass onto this laptop's hub, good until expires. It's nil,
// with no error, when this laptop isn't on a hub, and nil with why when
// the hub can't make one now.
func (d *Daemon) HubPass(ctx context.Context, expires time.Time) (*device.HubPass, error) {
	h, joined, err := d.pairs.Hub()
	if err != nil || !joined {
		return nil, err
	}
	wctx, cancel := context.WithTimeout(ctx, hubWait)
	hub, err := d.mesh.WaitPeer(wctx, h.Name)
	cancel()
	if err != nil {
		return nil, fmt.Errorf("this laptop can't reach its hub %s right now: %w", h.Addr, err)
	}
	if !hub.Has(wire.FeatHubOpenTokens) {
		return nil, fmt.Errorf("the hub %s runs an older displacer that can't make a pass for a teammate; update it with `displacer hub update`", h.Addr)
	}
	var tok wire.HubNodeToken
	if err := hub.Call(ctx, wire.MHubNodeToken, wire.HubNodeTokenParams{Open: true, Expires: expires}, &tok); err != nil {
		return nil, fmt.Errorf("the hub %s: %w", h.Addr, err)
	}
	return &device.HubPass{Addr: h.Addr, Fingerprint: h.Fingerprint, Token: tok.Token}, nil
}

// JoinHub puts this laptop on the hub pass names, checking the hub's
// certificate against the pass, and links to it. A laptop already on that
// hub has nothing to do; one on another hub is refused, since a laptop is
// on one hub at a time.
func (d *Daemon) JoinHub(ctx context.Context, pass device.HubPass) error {
	h, joined, err := d.pairs.Hub()
	if err != nil {
		return err
	}
	if joined {
		if h.Fingerprint == pass.Fingerprint {
			return nil
		}
		return fmt.Errorf("this laptop is on the hub %s, and the team you're joining uses %s; a laptop is on one hub at a time", h.Addr, pass.Addr)
	}
	addr := pass.Addr
	if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(addr, "7443")
	}
	dctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	p, err := tunnel.DialTCP(dctx, addr, tunnel.ClientConfig{Identity: d.identity, Fingerprint: pass.Fingerprint,
		Token: pass.Token, Node: d.nodeName})
	if err != nil {
		if strings.Contains(err.Error(), "unauthorized") {
			return fmt.Errorf("the team's hub at %s refused this invite's pass: an invite works once, until it expires, so ask for a new one (%w)", addr, err)
		}
		return fmt.Errorf("join the team's hub at %s: %w", addr, err)
	}
	_ = p.Close()
	if err := d.pairs.SaveHub(pairing.Hub{Name: p.Name, Addr: addr, Token: pass.Token, Fingerprint: pass.Fingerprint}); err != nil {
		return err
	}
	if err := d.pairs.SaveNodeName(d.nodeName); err != nil {
		return err
	}
	d.note("joined the hub %s as %s", addr, d.nodeName)
	d.linkAll()
	wctx, cancel := context.WithTimeout(ctx, hubWait)
	defer cancel()
	if _, err := d.mesh.WaitPeer(wctx, p.Name); err != nil {
		return fmt.Errorf("the hub %s: %w", addr, err)
	}
	return nil
}
