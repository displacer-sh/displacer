package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/version"
	"displacer.sh/displacer/internal/wire"
)

// A hub updates itself from its own release channel as an agent does
// (feature hubUpdate). A person can ask it to now, from here, and the
// daemon reads what its channel offered at its last check with each round
// of stats, for /v1/info.

// hubRelease is what the joined hub's channel offered at its last check,
// as the stats round last read it.
type hubRelease struct {
	mu sync.Mutex
	r  *wire.ReleaseStatus
}

func (h *hubRelease) get() *wire.ReleaseStatus {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.r
}

func (h *hubRelease) set(r *wire.ReleaseStatus) {
	h.mu.Lock()
	h.r = r
	h.mu.Unlock()
}

// hubUpdateRoutes serves POST /v1/hub/update.
func hubUpdateRoutes(mux *http.ServeMux, b Backend) {
	mux.HandleFunc("POST /v1/hub/update", func(w http.ResponseWriter, r *http.Request) {
		var in MachineUpdateRequest
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeJSON(w, nil, err)
			return
		}
		res, err := b.UpdateHub(r.Context(), in)
		writeJSON(w, res, err)
	})
}

// hubPeer is the joined hub's name and its session now.
func (d *Daemon) hubPeer() (string, *tunnel.Peer, error) {
	h, joined, err := d.pairs.Hub()
	if err != nil {
		return "", nil, err
	}
	if !joined {
		return "", nil, errors.New("no hub joined: displacer hub join HOST:PORT TOKEN")
	}
	p, err := d.mesh.Peer(h.Name)
	if err != nil {
		return h.Name, nil, fmt.Errorf("the hub %s isn't connected: %w", h.Name, err)
	}
	return h.Name, p, nil
}

// UpdateHub asks the joined hub to update itself now and, after an
// install, waits for it to come back, as UpdateMachine does for an agent.
// Only a team's owners and admins ask from here. The hub knows no team:
// it takes the ask from any node that joined it with its shared token.
func (d *Daemon) UpdateHub(ctx context.Context, in MachineUpdateRequest) (MachineUpdate, error) {
	if err := d.mustAdmin(); err != nil {
		return MachineUpdate{}, err
	}
	name, peer, err := d.hubPeer()
	out := MachineUpdate{Machine: name}
	if err != nil {
		return out, err
	}
	if err := wire.Need(name, peer.Version, wire.FeatHubUpdate); err != nil {
		return out, err
	}
	wait := in.Wait
	if wait <= 0 {
		wait = DefaultUpdateWait
	}
	var res wire.UpdateResult
	err = peer.Call(ctx, wire.MHubUpdate, wire.UpdateParams{Version: in.Version, AllowDowngrade: in.AllowDowngrade, Check: in.Check}, &res)
	if err != nil && !in.Check && closed(peer) {
		if back, werr := d.awaitRestart(ctx, name, peer, wait, "displacer-hub"); werr == nil && back.Version.Build != peer.Version.Build {
			return MachineUpdate{Machine: name, Outcome: UpdateDone, From: peer.Version.Build, To: back.Version.Build}, nil
		}
	}
	if err != nil {
		return out, fmt.Errorf("the hub %s: %w", name, err)
	}
	out.Outcome, out.From, out.Offered, out.Reason = res.Outcome, res.From, res.Offered, res.Reason
	d.log.Info("hub update", "hub", name, "outcome", res.Outcome, "from", res.From, "offered", res.Offered, "reason", res.Reason)
	if res.Outcome != wire.UpdateInstalling {
		return out, nil
	}
	back, err := d.awaitRestart(ctx, name, peer, wait, "displacer-hub")
	if err != nil {
		return out, fmt.Errorf("the hub %s installed %s and is restarting into it, but %w", name, res.Offered, err)
	}
	d.hubRel.set(nil) // its next check says what it offers now
	out.To = back.Version.Build
	if version.Compare(out.To, out.From) == 0 {
		out.Outcome = UpdateRolledBack
	} else {
		out.Outcome = UpdateDone
	}
	return out, nil
}

// sampleHubRelease reads what the joined hub's channel offered at its
// last check, for /v1/info. A hub that isn't connected, or predates
// hubUpdate, has nothing to say.
func (d *Daemon) sampleHubRelease(ctx context.Context) {
	name, peer, err := d.hubPeer()
	if err != nil || wire.Need(name, peer.Version, wire.FeatHubUpdate) != nil {
		d.hubRel.set(nil)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var r *wire.ReleaseStatus
	if err := peer.Call(ctx, wire.MHubRelease, nil, &r); err != nil {
		d.log.Debug("hub release", "hub", name, "err", err)
		return
	}
	d.hubRel.set(r)
}

// mustAdmin refuses a person who isn't one of their team's owners or
// admins. Out of a team, or in a team of one, they are its owner.
func (d *Daemon) mustAdmin() error {
	if d.dev == nil || !d.dev.InTeam() {
		return nil
	}
	st, err := d.dev.State()
	if err != nil {
		return err
	}
	dev, ok := st.DeviceByTLS(d.dev.TLS())
	if !ok {
		return nil
	}
	p, ok := st.Person(dev.Person)
	if !ok || p.Role == trust.RoleOwner || p.Role == trust.RoleAdmin {
		return nil
	}
	return fmt.Errorf("only the team's owners and admins update the hub, and you're a %s", p.Role)
}

// UpdateHub asks the joined hub to update itself now (the CLI's `hub
// update`).
func (cl *Client) UpdateHub(ctx context.Context, in MachineUpdateRequest) (MachineUpdate, error) {
	var out MachineUpdate
	return out, cl.do(ctx, "POST", "/v1/hub/update", in, &out)
}
