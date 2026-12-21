package daemon

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"displacer.sh/displacer/internal/device"
	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/pairing"
)

// A server is a node services may be placed on besides this machine: a
// machine of this device's team, reached with the device's certificate.
type server struct {
	Name        string
	Addr        string // host:port, or hub:NAME through the hub
	Fingerprint string // its TLS certificate, from its machine record
}

// Direct is the server's listening address, or "" if it's reached
// through the hub.
func (s server) Direct() string {
	if strings.HasPrefix(s.Addr, pairing.ViaHub) {
		return ""
	}
	return s.Addr
}

// servers is every server by name.
func (d *Daemon) servers() (map[string]server, error) {
	if d.dev == nil {
		return map[string]server{}, nil
	}
	ms, err := d.dev.Machines()
	if errors.Is(err, device.ErrNoTeam) {
		err = nil
	}
	return serversOf(ms), err
}

// serversOf is the team's machines as servers: one with no address is
// reached through the hub.
func serversOf(ms []device.MachineInfo) map[string]server {
	out := make(map[string]server, len(ms))
	for _, m := range ms {
		addr := m.Addr
		if addr == "" {
			addr = pairing.ViaHub + m.Name
		}
		out[m.Name] = server{Name: m.Name, Addr: addr, Fingerprint: m.TLS}
	}
	return out
}

// server looks one up by name.
func (d *Daemon) server(name string) (server, bool, error) {
	all, err := d.servers()
	s, ok := all[name]
	return s, ok, err
}

// findServer resolves a server by name or address; an empty ref means
// the only one.
func (d *Daemon) findServer(ref string) (server, error) {
	all, err := d.servers()
	if err != nil && len(all) == 0 {
		return server{}, err
	}
	return findIn(all, ref)
}

// findIn resolves ref among all.
func findIn(all map[string]server, ref string) (server, error) {
	if ref == "" {
		switch len(all) {
		case 0:
			return server{}, errors.New("no team machine; `displacer machine add` adds one")
		case 1:
			for _, s := range all {
				return s, nil
			}
		}
		names := make([]string, 0, len(all))
		for n := range all {
			names = append(names, n)
		}
		sort.Strings(names)
		return server{}, fmt.Errorf("several servers (%s); pick one with `displacer role remote NAME` or --remote", strings.Join(names, ", "))
	}
	if s, ok := all[ref]; ok {
		return s, nil
	}
	for _, s := range all {
		if s.Addr == ref {
			return s, nil
		}
	}
	return server{}, fmt.Errorf("no team machine named or at %q", ref)
}

// linkServer keeps a link to a server up. It dials the server's saved
// address first, then where the server last said it listens.
func (d *Daemon) linkServer(s server) {
	d.mesh.AddLink(mesh.LinkSpec{Name: s.Name, Kind: device.MachineKind, Fingerprint: s.Fingerprint,
		Addrs: d.reach.addrs(s), Relays: d.hubRelays(), Dial: true, Cred: d.dev.Cred})
}

// serverAddrs is the address to dial a server at; none when it is reached
// through the hub.
func serverAddrs(s server) []string {
	if s.Direct() == "" {
		return nil
	}
	return []string{s.Direct()}
}
