package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/pairing"
	"displacer.sh/displacer/internal/tunnel"
)

// newDoctorCmd is `displacer doctor`. It checks, one step at a time, each
// way this machine can reach a team machine: its address (name, port,
// certificate) and the hub (its token, and the machine on it), then the
// daemon's own link, and says what to do about what fails. The team's
// machines come from the daemon.
func newDoctorCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "doctor [MACHINE]",
		Short: "Check why a team machine can or can't be reached, step by step",
		Long: `Check each way this machine reaches a team machine (every one, without
MACHINE): its address (the name resolves, the port answers, the certificate
is the one in its record) and the hub (this machine joined it, the hub
takes its token, and the machine is on it). Then show the daemon's own
link to it, and say what to fix.

A machine reached only by a LAN address (devbox.local) can't be reached away
from that LAN unless it is also on the hub.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := e.ensured()
			if err != nil {
				return err
			}
			all, err := cl.Machines(cmd.Context())
			if err != nil {
				return err
			}
			var ms []daemon.MachineView
			for _, m := range all {
				if len(args) == 0 || m.Name == args[0] {
					ms = append(ms, m)
				}
			}
			if len(args) == 1 && len(ms) == 0 {
				return fmt.Errorf("no team machine named %s; `displacer machine ls` lists them", args[0])
			}
			if len(ms) == 0 {
				fmt.Println("Your team has no machines. Add one with `displacer machine add` (the agent prints a code).")
				return nil
			}
			d := doctor{e: e, ctx: cmd.Context(), cl: cl}
			if d.id, err = tunnel.LoadOrCreateIdentity(daemon.IdentityDir(e.cfg.Dir)); err != nil {
				return err
			}
			d.hub, d.hubJoined, err = e.pairs.Hub()
			if err != nil {
				return err
			}
			d.checkHub()
			failed := false
			for _, m := range ms {
				if !d.checkMachine(m) {
					failed = true
				}
			}
			if failed {
				return errors.New("some machines can't be reached everywhere; see above")
			}
			return nil
		},
	}
}

// doctor is one run of `displacer doctor`: what it checks with and what
// it found about the hub, which every machine's checks share.
type doctor struct {
	e         *env
	ctx       context.Context
	cl        *daemon.Client
	id        *tunnel.Identity // the daemon's, as the hub knows this machine
	hub       pairing.Hub
	hubJoined bool // this machine joined a hub
	hubOK     bool // and the hub takes it
}

// step prints one check's line: a mark, what was checked, and the detail.
func (d *doctor) step(ok bool, what, detail string) {
	mark := "✓"
	if !ok {
		mark = "✗"
	}
	fmt.Printf("  %s %-34s %s\n", mark, what, detail)
}

// checkHub checks this machine's hub, once.
func (d *doctor) checkHub() {
	if !d.hubJoined {
		fmt.Println("hub: none joined (machines are reached only at their own addresses)")
		fmt.Println()
		return
	}
	fmt.Printf("hub %s at %s\n", d.hub.Name, d.hub.Addr)
	if !d.reachAddr(d.hub.Addr, d.hub.Fingerprint) || !d.hubToken() {
		fmt.Printf("  → the hub doesn't take this machine: check it runs, that %s is open to this network, and its token\n", d.hub.Addr)
	} else {
		d.hubOK = true
	}
	fmt.Println()
}

// hubToken checks the hub takes its token from this machine.
func (d *doctor) hubToken() bool {
	ctx, cancel := context.WithTimeout(d.ctx, 10*time.Second)
	defer cancel()
	p, err := tunnel.DialTCP(ctx, d.hub.Addr, tunnel.ClientConfig{Identity: d.id, Fingerprint: d.hub.Fingerprint,
		Token: d.hub.Token, Node: d.e.nodeName()})
	if err != nil {
		d.step(false, "token", err.Error())
		return false
	}
	_ = p.Close()
	d.step(true, "token", "accepted")
	return true
}

// checkMachine checks one machine and reports whether it can be reached
// both here and away from its LAN.
func (d *doctor) checkMachine(m daemon.MachineView) bool {
	addr := m.Addr
	if strings.HasPrefix(addr, pairing.ViaHub) {
		addr = ""
	}
	fmt.Printf("%s (%s, certificate %s…)\n", m.Name, orDash(addr), short(m.TLS))
	directOK := false
	if addr != "" {
		directOK = d.reachAddr(addr, m.TLS)
	}
	onHub, hubErr := d.checkOnHub(m)
	d.step(m.Connected, "the daemon's link", d.daemonLinkOf(m))
	d.addrNote(m)
	ok := directOK || onHub
	switch {
	case onHub && (directOK || addr == ""):
		fmt.Println("  all good: reachable here, and anywhere this machine can reach the hub")
	case directOK && !d.hubJoined:
		fmt.Printf("  → reachable on this network only. To reach it from anywhere, run a hub, join it here (`displacer hub join`), and start %s's agent with --hub and DISPLACER_HUB_TOKEN\n", m.Name)
	case directOK && d.hubOK:
		fmt.Printf("  → reachable on this network only: %s isn't on the hub, so away from here it will be down.\n"+
			"    Put it on the hub now, while you can reach it: in its agent.env (/etc/displacer/agent.env) set\n"+
			"    DISPLACER_HUB=%s and DISPLACER_HUB_TOKEN, then restart the agent.\n", m.Name, d.hub.Addr)
		ok = false
	case !ok && hubErr != nil && strings.Contains(hubErr.Error(), "isn't on the hub") && addr != "":
		fmt.Printf("  → %s isn't reachable here and isn't on the hub. On its own LAN (or over SSH), put it on the hub:\n"+
			"    set DISPLACER_HUB and DISPLACER_HUB_TOKEN in its agent.env and restart the agent.\n", m.Name)
	case !ok:
		fmt.Println("  → not reachable from here; the failed steps above say where it stops")
	}
	fmt.Println()
	return ok
}

// addrNote warns when m is reached at an address it doesn't report, so it
// can't be found again if that IP changes (daemon.AgentInfo.AddrWhy).
func (d *doctor) addrNote(m daemon.MachineView) {
	in, err := d.cl.Info(d.ctx)
	if err != nil {
		return
	}
	for _, a := range in.Agents {
		if a.Name == m.Name && a.AddrWhy != "" {
			d.step(false, "an address it keeps", a.AddrWhy)
			fmt.Printf("  → %s\n", a.AddrFix)
		}
	}
}

// daemonLinkOf is the daemon's link to m, with why it is down if it is.
func (d *doctor) daemonLinkOf(m daemon.MachineView) string {
	if in, err := d.cl.Info(d.ctx); err == nil {
		for _, a := range in.Agents {
			if a.Name == m.Name {
				return daemonLink(a)
			}
		}
	}
	if m.Connected {
		return m.Path
	}
	return "down"
}

// reachAddr checks a direct address step by step: name, port, certificate.
func (d *doctor) reachAddr(addr, pinned string) bool {
	ctx, cancel := context.WithTimeout(d.ctx, 10*time.Second)
	defer cancel()
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		d.step(false, "address "+addr, err.Error())
		return false
	}
	if net.ParseIP(host) == nil {
		ips, err := net.DefaultResolver.LookupHost(ctx, host)
		if err != nil {
			why := "doesn't resolve here"
			if strings.HasSuffix(host, ".local") {
				why += " (an mDNS name: only on its own LAN)"
			}
			d.step(false, "resolve "+host, why)
			return false
		}
		d.step(true, "resolve "+host, strings.Join(ips, ", "))
	}
	conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", addr)
	if err != nil {
		d.step(false, "connect "+addr, unwrapNet(err))
		return false
	}
	start := time.Now()
	fp, err := tunnel.Probe(ctx, conn)
	if err != nil {
		d.step(false, "TLS", err.Error())
		return false
	}
	d.step(true, "connect "+addr, time.Since(start).Round(time.Millisecond).String())
	if fp != pinned {
		d.step(false, "certificate", fmt.Sprintf("is %s…, expected %s…: rebuilt, or another machine at this address", short(fp), short(pinned)))
		return false
	}
	d.step(true, "certificate", "the expected one")
	return true
}

// checkOnHub checks the machine is on the hub, as the hub sees it.
func (d *doctor) checkOnHub(m daemon.MachineView) (bool, error) {
	if !d.hubJoined || !d.hubOK {
		return false, errors.New("no hub")
	}
	ctx, cancel := context.WithTimeout(d.ctx, 20*time.Second)
	defer cancel()
	mh, fp, err := probeViaHub(ctx, d.id, d.e.nodeName(), d.hub, m.Name)
	if mh != nil {
		defer mh.Close()
	}
	if err != nil {
		d.step(false, "on the hub", err.Error())
		return false, err
	}
	if fp != m.TLS {
		d.step(false, "on the hub", fmt.Sprintf("a node named %s is there with certificate %s…, not %s…", m.Name, short(fp), short(m.TLS)))
		return false, errors.New("other certificate")
	}
	d.step(true, "on the hub", "as "+m.Name+", the expected certificate")
	return true, nil
}

// daemonLink is the daemon's link to a machine in words: its path, or
// down and why.
func daemonLink(a daemon.AgentInfo) string {
	if a.Connected {
		if a.Via != "" {
			return a.Path + " via " + a.Via
		}
		return a.Path
	}
	if a.Why != "" {
		return "down: " + a.Why
	}
	return "down"
}

// unwrapNet is a dial error without Go's "dial tcp ADDR:" prefix.
func unwrapNet(err error) string {
	var op *net.OpError
	if errors.As(err, &op) && op.Err != nil {
		return op.Err.Error()
	}
	return err.Error()
}

// short is the first 12 characters of a certificate fingerprint, enough
// to tell two apart on screen.
func short(fp string) string {
	if len(fp) > 12 {
		return fp[:12]
	}
	return fp
}
