package demo

import (
	"context"
	"errors"
	"strings"
	"time"

	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/device"
	"displacer.sh/displacer/internal/wire"
)

// The Machines pages' sources: the machines' records with their tags,
// their builds, and adding and removing one. Adding shows the flow (six
// words, then "added") but changes nothing.

var _ machineAdmin = (*Daemon)(nil)

// tags are each machine's kind and region.
var tags = map[string][]string{
	"devbox":    {"mac-mini", "home-lan"},
	"edge-fra":  {"vps", "fra1"},
	"hetzner-1": {"hetzner-ax52", "fsn1"},
	"hetzner-2": {"hetzner-ax52", "hel1"},
}

// WebMachines is the four servers, each at a made-up address.
func (d *Daemon) WebMachines() ([]daemon.MachineView, error) {
	out := []daemon.MachineView{}
	for _, m := range machines[1:] {
		out = append(out, daemon.MachineView{MachineInfo: device.MachineInfo{Name: m.name, Tags: tags[m.name],
			Addr: m.name + ".acme.internal:7443"}, Connected: !d.down(m.name), Path: m.link})
	}
	return out, nil
}

// demoWords are the six words every demo agent offers.
var demoWords = []string{"harbor", "lantern", "orbit", "maple", "quartz", "tundra"}

// OfferMachine offers the same six words for any code that isn't blank.
func (d *Daemon) OfferMachine(_ context.Context, name, _, code string) (wire.EnrollOffer, error) {
	if strings.TrimSpace(code) == "" {
		return wire.EnrollOffer{}, errors.New("no code")
	}
	return wire.EnrollOffer{Name: name, Words: demoWords}, nil
}

// ConfirmMachine says the machine was added, through the hub.
func (d *Daemon) ConfirmMachine(_ context.Context, name string, tags []string) (device.MachineInfo, error) {
	return device.MachineInfo{Name: name, Tags: tags, Addr: "hub:" + name}, nil
}

// CancelMachine does nothing.
func (d *Daemon) CancelMachine(string) {}

// RemoveMachine changes nothing.
func (d *Daemon) RemoveMachine(context.Context, string) error { return errDemo }

// history is a machine's last five minutes with a sample every 5 s. CPU
// wanders around the machine's figure and ends on it. The wander is seeded
// from the name, so a machine's history is the same on every run.
func (d *Daemon) history(m machine, containers int) []wire.MachineStats {
	const n = 60
	base := m.coresUsed / m.cores * 100
	h := 0
	for i, c := range m.name {
		h += int(c) * (i + 7)
	}
	out := make([]wire.MachineStats, n)
	v := base
	for i := range out {
		h = (h*1103515245 + 12345) & 0x7fffffff
		v = max(2, min(98, v+(float64(h%1000)/1000-.5)*8+(base-v)*.25))
		if i == n-1 {
			v = base
		}
		disk := m.gb * 12
		out[i] = wire.MachineStats{Time: d.started.Add(time.Duration(i-n+1) * 5 * time.Second), CPUs: int(m.cores), CPUPercent: v,
			MemUsed: uint64((m.gbUsed + (v-base)/400*m.gb) * (1 << 30)), MemTotal: uint64(m.gb * (1 << 30)),
			DiskUsed: uint64(disk * .4 * (1 << 30)), Containers: containers}
		if m.link != "local" {
			out[i].DiskTotal = uint64(disk * (1 << 30))
		}
	}
	return out
}

// version sets a machine's build: 0.9.3 with every
// feature on most, an older release on edge-fra, and on hetzner-2 a build from
// before versions. How each fits is wire.Compare's, as the daemon says it.
func version(a *daemon.AgentInfo) {
	all := []string{"stats", "drain", "snapshot", "versions"}
	this := wire.Version{Build: "0.9.3", Proto: 1, MinProto: 1, Features: all}
	peer, probed := this, true
	switch a.Name {
	case "edge-fra":
		peer = wire.Version{Build: "0.8.4", Proto: 1, MinProto: 1, Features: all[:2]}
	case "hetzner-2":
		peer = wire.Version{}
	}
	c := wire.Compare(localNode, this, a.Name, peer, all[:2], probed)
	a.Build, a.Proto, a.Features, a.Legacy, a.Compat = peer.Build, peer.Proto, peer.Features, peer.Legacy(), &c
}

// release is what each machine's channel offered at its last check: 0.9.3,
// which do would take; hetzner-1 has no channel, and hetzner-2 predates
// release checks.
func release(a *daemon.AgentInfo) {
	switch a.Name {
	case "hetzner-1", "hetzner-2":
		return
	}
	at := time.Now().Add(-4 * time.Minute)
	a.Release = &wire.ReleaseStatus{Offered: "0.9.3", Newer: a.Name == "edge-fra", Checked: at}
}

// UpdateMachine answers as an agent would: do takes 0.9.3, after a
// moment's restart when it is not only a check; the others are current or
// have no channel to take one from.
func (d *Daemon) UpdateMachine(ctx context.Context, machine string, in daemon.MachineUpdateRequest) (daemon.MachineUpdate, error) {
	out := daemon.MachineUpdate{Machine: machine, From: "0.9.3", Offered: "0.9.3"}
	switch machine {
	case "edge-fra":
		out.From, out.To = "0.8.4", "0.9.3"
		if in.Check {
			out.Outcome = wire.UpdateAvailable
			return out, nil
		}
		select {
		case <-time.After(3 * time.Second):
		case <-ctx.Done():
			return out, ctx.Err()
		}
		out.Outcome = daemon.UpdateDone
		return out, nil
	case "hetzner-1", "hetzner-2":
		return daemon.MachineUpdate{}, errors.New(machine + " has no release channel: install a signed release on it first")
	}
	out.Outcome = wire.UpdateCurrent
	return out, nil
}

// hubVersion is the hub's build and release: 0.9.2, and its channel
// offers 0.9.3, which it would take.
func hubVersion(a *daemon.AgentInfo) {
	this := wire.Version{Build: "0.9.3", Proto: 1, MinProto: 1}
	peer := wire.Version{Build: "0.9.2", Proto: 1, MinProto: 1, Features: []string{wire.FeatHubUpdate}}
	c := wire.Compare(localNode, this, "hub", peer, nil, true)
	a.Build, a.Proto, a.Features, a.Compat = peer.Build, peer.Proto, peer.Features, &c
	a.Release = &wire.ReleaseStatus{Offered: "0.9.3", Newer: true, Checked: time.Now().Add(-9 * time.Minute)}
}

// UpdateHub answers as the hub would: it takes 0.9.3 after a moment's
// restart when it is not only a check.
func (d *Daemon) UpdateHub(ctx context.Context, in daemon.MachineUpdateRequest) (daemon.MachineUpdate, error) {
	out := daemon.MachineUpdate{Machine: "hub", From: "0.9.2", Offered: "0.9.3", To: "0.9.3"}
	if in.Check {
		out.Outcome = wire.UpdateAvailable
		return out, nil
	}
	select {
	case <-time.After(3 * time.Second):
	case <-ctx.Done():
		return out, ctx.Err()
	}
	out.Outcome = daemon.UpdateDone
	return out, nil
}
