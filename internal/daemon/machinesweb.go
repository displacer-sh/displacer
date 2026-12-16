package daemon

import (
	"context"
	"errors"
	"strings"

	"displacer.sh/displacer/internal/device"
	"displacer.sh/displacer/internal/wire"
)

// The team's machine records, and adding and removing a machine. The
// socket's /v1/machines/offer, /confirm, /cancel and /rm use these, and so
// do the app's routes through Backend, so the two can't drift.

// errNoTeam is a machine operation on a daemon without a team's device.
var errNoTeam = errors.New("this laptop isn't in a team yet")

// WebMachines is the team's machines, and whether this daemon is linked to
// each.
func (d *Daemon) WebMachines() ([]MachineView, error) {
	if d.dev == nil {
		return nil, errNoTeam
	}
	return d.machineViews()
}

// OfferMachine connects to a machine's agent with the one-time code it
// printed, and returns the six words it offers, for the person to compare
// with the words the agent printed. ConfirmMachine adds it;
// CancelMachine drops it.
func (d *Daemon) OfferMachine(ctx context.Context, name, addr, code string) (wire.EnrollOffer, error) {
	if d.dev == nil {
		return wire.EnrollOffer{}, errNoTeam
	}
	return d.dev.OfferMachine(ctx, name, addr, code)
}

// ConfirmMachine adds a machine that offered itself, with tags, and links
// to it with the team's credential.
func (d *Daemon) ConfirmMachine(ctx context.Context, name string, tags []string) (device.MachineInfo, error) {
	if d.dev == nil {
		return device.MachineInfo{}, errNoTeam
	}
	m, err := d.dev.ConfirmMachine(ctx, name, tags)
	d.dropEnrolling(name)
	if err == nil {
		d.linkAll()
	}
	return m, err
}

// CancelMachine drops a machine's offer.
func (d *Daemon) CancelMachine(name string) {
	if d.dev == nil {
		return
	}
	d.dev.CancelMachine(name)
	d.dropEnrolling(name)
}

// RemoveMachine takes a machine out of the team.
func (d *Daemon) RemoveMachine(ctx context.Context, name string) error {
	if d.dev == nil {
		return errNoTeam
	}
	return d.dev.RemoveMachine(ctx, name)
}

// HostOf names a machine's host for its vendor mark. Its tags come
// first: a tag "host:hetzner", or a tag that is a vendor's key itself
// ("hetzner", "aws", "apple", …). Else the cloud the machine said it's
// in, else "kubernetes" for a cluster. "" when nothing says.
func (d *Daemon) HostOf(machine string) string {
	if d.dev != nil {
		if ms, err := d.dev.Machines(); err == nil {
			for _, m := range ms {
				if h := hostTag(m.Tags); m.Name == machine && h != "" {
					return h
				}
			}
		}
	}
	return platformHost(d.platformOf(machine))
}

// platformHost is the host mark a machine's platform names: its cloud,
// else a cluster's; "" when it names neither.
func platformHost(p *wire.Platform) string {
	switch {
	case p == nil:
		return ""
	case p.Provider != "":
		return p.Provider
	case p.Engine == "kubernetes":
		return "kubernetes"
	}
	return ""
}

// hostVendors are the vendor keys a tag may name, as the app's host marks
// know them.
var hostVendors = []string{"akamai", "alibabacloud", "apple", "aws", "digitalocean", "docker", "github", "googlecloud",
	"hetzner", "intel", "kubernetes", "linux", "ovh", "raspberrypi", "scaleway", "vultr"}

// hostTag is the host a machine's tags name: a "host:NAME" tag, else a tag
// that is a vendor key itself.
func hostTag(tags []string) string {
	for _, t := range tags {
		t = strings.ToLower(t)
		if v, ok := strings.CutPrefix(t, "host:"); ok {
			return v
		}
		for _, k := range hostVendors {
			if t == k {
				return k
			}
		}
	}
	return ""
}
