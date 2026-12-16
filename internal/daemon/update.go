package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/version"
	"displacer.sh/displacer/internal/wire"
)

// A person can ask a team machine to update itself now: the agent checks
// its own release channel with its own keys, so nothing here can make it
// install a build its keys didn't sign. After an install the agent
// restarts, and the update counts as done when it comes back running the
// new build.

// stalePeerGrace is how long a session running the old build may stay up
// after the one asked over ended, before it counts as the agent back on
// its old build (another session of the old process, not yet closed).
const stalePeerGrace = 3 * time.Second

// MachineUpdateRequest is an update asked of a team machine.
type MachineUpdateRequest struct {
	Version        string        `json:"version,omitempty"` // the release to expect; "" for the channel's
	AllowDowngrade bool          `json:"allowDowngrade,omitempty"`
	Check          bool          `json:"check,omitempty"` // say what would happen; install nothing
	Wait           time.Duration `json:"wait,omitempty"`  // for the agent to come back; 0 is DefaultUpdateWait
}

// What came of an update, besides wire's current, available and refused.
const (
	UpdateDone       = "updated"    // it came back running the new build
	UpdateRolledBack = "rolledBack" // it came back running the old one
)

// MachineUpdate is what came of an update asked of a machine.
type MachineUpdate struct {
	Machine string `json:"machine"`
	Outcome string `json:"outcome"` // current, available, refused, updated or rolledBack
	From    string `json:"from"`    // the build it ran when asked
	To      string `json:"to,omitempty"`
	Offered string `json:"offered,omitempty"` // the channel's release
	Reason  string `json:"reason,omitempty"`  // refused: why
}

// updateRoutes serves POST /v1/machines/{name}/update.
func updateRoutes(mux *http.ServeMux, b Backend) {
	mux.HandleFunc("POST /v1/machines/{name}/update", func(w http.ResponseWriter, r *http.Request) {
		var in MachineUpdateRequest
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeJSON(w, nil, err)
			return
		}
		res, err := b.UpdateMachine(r.Context(), r.PathValue("name"), in)
		writeJSON(w, res, err)
	})
}

// UpdateMachine asks machine to update itself now and, after an install,
// waits for it to come back. A session that ends before the reply comes
// may mean the agent installed and restarted already: what it runs when
// it's back says whether it updated.
func (d *Daemon) UpdateMachine(ctx context.Context, machine string, in MachineUpdateRequest) (MachineUpdate, error) {
	out := MachineUpdate{Machine: machine}
	wait := in.Wait
	if wait <= 0 {
		wait = DefaultUpdateWait
	}
	switch {
	case machine == d.nodeName || machine == "local":
		return out, fmt.Errorf("%s is this computer: update displacer here through the app or Homebrew", d.nodeName)
	case isHubAgent(machine):
		return out, errors.New("a hub is updated with displacer hub update, not machine update")
	}
	if err := (nodes{d}).Ensure(ctx, machine); err != nil {
		return out, err
	}
	res, peer, err := controller.NewRemoteNode(machine, d.mesh.Peer).Update(ctx,
		wire.UpdateParams{Version: in.Version, AllowDowngrade: in.AllowDowngrade, Check: in.Check})
	if err != nil && peer != nil && !in.Check && closed(peer) {
		if back, werr := d.awaitRestart(ctx, machine, peer, wait, "displacer-agent"); werr == nil && back.Version.Build != peer.Version.Build {
			return MachineUpdate{Machine: machine, Outcome: UpdateDone, From: peer.Version.Build, To: back.Version.Build}, nil
		}
	}
	if err != nil {
		return out, fmt.Errorf("%s: %w", machine, err)
	}
	out.Outcome, out.From, out.Offered, out.Reason = res.Outcome, res.From, res.Offered, res.Reason
	d.log.Info("machine update", "machine", machine, "outcome", res.Outcome, "from", res.From, "offered", res.Offered, "reason", res.Reason)
	if res.Outcome != wire.UpdateInstalling {
		return out, nil
	}
	back, err := d.awaitRestart(ctx, machine, peer, wait, "displacer-agent")
	if err != nil {
		return out, fmt.Errorf("%s installed %s and is restarting into it, but %w", machine, res.Offered, err)
	}
	out.To = back.Version.Build
	if version.Compare(out.To, out.From) == 0 {
		out.Outcome = UpdateRolledBack
	} else {
		out.Outcome = UpdateDone
	}
	return out, nil
}

// awaitRestart waits for machine's session old to end and a session from
// the restarted agent or hub to come up, at most wait. unit is its systemd
// unit, for where to read why it didn't. A session on the old build
// is a rollback, or another session of the old process that hasn't closed
// yet: it gets stalePeerGrace to close before it counts.
func (d *Daemon) awaitRestart(ctx context.Context, machine string, old *tunnel.Peer, wait time.Duration, unit string) (*tunnel.Peer, error) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	select {
	case <-old.Done():
	case <-ctx.Done():
		return nil, fmt.Errorf("it hasn't restarted after %s", wait)
	}
	t := time.NewTicker(250 * time.Millisecond)
	defer t.Stop()
	var seen *tunnel.Peer
	var since time.Time
	for {
		if p, err := d.mesh.Peer(machine); err == nil && p != old && !closed(p) {
			if p.Version.Build != old.Version.Build {
				return p, nil
			}
			if p != seen {
				seen, since = p, time.Now()
			} else if time.Since(since) >= stalePeerGrace {
				return p, nil
			}
		}
		select {
		case <-t.C:
		case <-ctx.Done():
			return nil, fmt.Errorf("it hasn't come back after %s: see its log (journalctl -u %s)", wait, unit)
		}
	}
}

// releaseOf is what machine's release channel offered at its last check,
// from its newest stats sample: nil when it has no channel, hasn't
// checked yet, predates updateNow or hasn't been sampled.
func (d *Daemon) releaseOf(machine string) *wire.ReleaseStatus {
	s, _ := d.lastStats(machine)
	return s.Release
}

// platformOf is what a machine runs on, as its last stats said; nil
// before it has answered, or from a build that doesn't say.
func (d *Daemon) platformOf(machine string) *wire.Platform {
	s, _ := d.lastStats(machine)
	return s.Platform
}

// lastStats is a machine's latest stats sample, if it has one.
func (d *Daemon) lastStats(machine string) (wire.MachineStats, bool) {
	b := d.stats
	if b == nil {
		return wire.MachineStats{}, false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	r := b.machines[machine]
	if r == nil {
		return wire.MachineStats{}, false
	}
	return r.last()
}

// closed says whether p's session has ended.
func closed(p *tunnel.Peer) bool {
	select {
	case <-p.Done():
		return true
	default:
		return false
	}
}

// UpdateMachine asks a team machine to update itself now (the CLI's
// `machine update`).
func (cl *Client) UpdateMachine(ctx context.Context, machine string, in MachineUpdateRequest) (MachineUpdate, error) {
	var out MachineUpdate
	return out, cl.do(ctx, "POST", "/v1/machines/"+url.PathEscape(machine)+"/update", in, &out)
}
