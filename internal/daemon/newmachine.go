package daemon

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"displacer.sh/displacer/internal/device"
	"displacer.sh/displacer/internal/wire"
)

// New servers that join with a credential from `displacer machine new`:
// the socket API that makes and cancels them, and the loop that adds each
// one once it waits on the hub (device.AddPending). The CLI renders the
// user-data (internal/provision).

// tryPendingEvery is how often the daemon looks for a pending machine on
// the hub.
const tryPendingEvery = 15 * time.Second

// errNeedsHub is `machine new` on a laptop that hasn't joined a hub.
var errNeedsHub = errors.New("a new server joins through a hub, and this laptop hasn't joined one: " +
	"run `displacer hub join HOST:PORT TOKEN` with your hub's address and token " +
	"(`displacer hub` on a server everyone can reach runs one), then run this again")

// NewMachineRequest asks for a join credential for a server named Name,
// good for Expires, that joins with Tags.
type NewMachineRequest struct {
	Name    string
	Expires time.Duration
	Tags    []string
	// SharedHubToken gives the server the hub's shared token instead of a
	// one-time one, for a hub too old to make those.
	SharedHubToken bool
}

// NewMachine is a new server's join credential and what else its
// user-data needs: the team's name, and the hub this laptop joined with a
// token for the server and the hub's certificate.
type NewMachine struct {
	Name           string    `json:"name"`
	Team           string    `json:"team"`
	Credential     string    `json:"credential"`
	Expires        time.Time `json:"expires"`
	Hub            string    `json:"hub"`
	HubToken       string    `json:"hubToken"`
	HubFingerprint string    `json:"hubFingerprint"`
	// SharedHubToken says HubToken is the hub's shared token.
	SharedHubToken bool `json:"sharedHubToken,omitempty"`
}

// errOldHub is `machine new` through a hub that can't make one-time tokens.
var errOldHub = errors.New("the hub runs an older displacer that can't make a one-time token for a new server: " +
	"update the hub, or pass --shared-hub-token to put the hub's shared token in the user-data, " +
	"where it stays readable for the server's life")

// hubWait is how long `machine new` waits for this laptop's hub link.
const hubWait = 10 * time.Second

// PendingView is a machine waiting to join, and why it hasn't yet.
type PendingView struct {
	device.PendingMachine
	Why string `json:"why,omitempty"`
}

// newcomers is what the last try said about each pending machine.
type newcomers struct {
	mu  sync.Mutex
	why map[string]string
}

// set records why name isn't in yet; "" once it is.
func (n *newcomers) set(name, why string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.why == nil {
		n.why = map[string]string{}
	}
	n.why[name] = why
}

func (n *newcomers) get(name string) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.why[name]
}

// newMachineRoutes serves making, listing and cancelling join credentials
// for new servers.
func (d *Daemon) newMachineRoutes(mux *http.ServeMux) {
	post(mux, "/v1/machines/new", d.newMachine)
	get(mux, "/v1/machines/pending", func(*http.Request) (any, error) { return d.pendingViews() })
	post(mux, "/v1/machines/pending/cancel", func(ctx context.Context, in nameRequest) (any, error) {
		if err := d.dev.CancelPending(in.Name); err != nil {
			return nil, err
		}
		d.revokeHubToken(ctx, in.Name)
		return nil, nil
	})
}

// newMachine makes a join credential, if this laptop is on a hub a new
// server can join through, and a one-time hub token for the server.
func (d *Daemon) newMachine(ctx context.Context, in NewMachineRequest) (any, error) {
	h, joined, err := d.pairs.Hub()
	if err != nil {
		return nil, err
	}
	if !joined {
		return nil, errNeedsHub
	}
	wctx, cancel := context.WithTimeout(ctx, hubWait)
	hub, err := d.mesh.WaitPeer(wctx, h.Name)
	cancel()
	if err != nil {
		return nil, fmt.Errorf("this laptop can't reach its hub %s right now: %w", h.Addr, err)
	}
	if !hub.Has(wire.FeatHubNodeTokens) && !in.SharedHubToken {
		return nil, errOldHub
	}
	cred, err := d.dev.NewPending(in.Name, in.Expires, in.Tags)
	if err != nil {
		return nil, err
	}
	out := NewMachine{Name: in.Name, Credential: cred.String(), Expires: cred.Expires, Hub: h.Addr,
		HubFingerprint: h.Fingerprint, HubToken: h.Token, SharedHubToken: true}
	if hub.Has(wire.FeatHubNodeTokens) {
		var tok wire.HubNodeToken
		err := hub.Call(ctx, wire.MHubNodeToken, wire.HubNodeTokenParams{Name: in.Name, Expires: cred.Expires}, &tok)
		if err != nil {
			_ = d.dev.CancelPending(in.Name)
			return nil, fmt.Errorf("the hub: %w", err)
		}
		out.HubToken, out.SharedHubToken = tok.Token, false
	}
	st, err := d.dev.State()
	if err != nil {
		return nil, err
	}
	out.Team = st.TeamName()
	d.note("made a join credential for machine %s, good until %s", in.Name, cred.Expires.Local().Format("Jan 2 15:04"))
	return out, nil
}

// revokeHubToken drops name's one-time hub token, if the hub has one. The
// join credential is already gone, so a failure here only leaves a token
// that expires with it.
func (d *Daemon) revokeHubToken(ctx context.Context, name string) {
	h, joined, err := d.pairs.Hub()
	if err != nil || !joined {
		return
	}
	hub, err := d.mesh.Peer(h.Name)
	if err != nil || !hub.Has(wire.FeatHubNodeTokens) {
		return
	}
	if err := hub.Call(ctx, wire.MHubNodeToken, wire.HubNodeTokenParams{Name: name, Revoke: true}, nil); err != nil {
		d.log.Warn("couldn't revoke the hub's one-time token", "machine", name, "err", err)
	}
}

// pendingViews is every pending machine with why it isn't in yet.
func (d *Daemon) pendingViews() ([]PendingView, error) {
	ps, err := d.dev.PendingMachines()
	if err != nil {
		return nil, err
	}
	out := make([]PendingView, 0, len(ps))
	for _, p := range ps {
		out = append(out, PendingView{PendingMachine: p, Why: d.newbies.get(p.Name)})
	}
	return out, nil
}

// pendingLoop adds pending machines as they reach the hub, until ctx ends.
func (d *Daemon) pendingLoop(ctx context.Context) {
	for {
		d.tryPending(ctx)
		select {
		case <-time.After(tryPendingEvery):
		case <-ctx.Done():
			return
		}
	}
}

// tryPending tries to add each pending machine once.
func (d *Daemon) tryPending(ctx context.Context) {
	ps, err := d.dev.PendingMachines()
	if err != nil || len(ps) == 0 {
		return
	}
	if _, joined, _ := d.pairs.Hub(); !joined {
		for _, p := range ps {
			d.newbies.set(p.Name, "this laptop isn't on a hub: `displacer hub join`")
		}
		return
	}
	for _, p := range ps {
		tctx, cancel := context.WithTimeout(ctx, time.Minute)
		mi, err := d.dev.AddPending(tctx, p.Name)
		cancel()
		d.dropEnrolling(p.Name)
		if err != nil {
			d.newbies.set(p.Name, pendingWhy(err))
			d.log.Debug("pending machine not added yet", "machine", p.Name, "err", err)
			continue
		}
		d.newbies.set(p.Name, "")
		d.linkAll()
		d.note("added machine %s: it joined with the credential `displacer machine new` made", mi.Name)
	}
}

// pendingWhy says in words why a pending machine isn't in yet.
func pendingWhy(err error) string {
	s := err.Error()
	switch {
	case strings.Contains(s, "is not connected"), strings.Contains(s, "isn't on the hub"):
		return "it hasn't reached the hub yet"
	case strings.Contains(s, "didn't prove it holds the token"):
		return "a server on the hub under this name doesn't hold the join code, so it wasn't added"
	}
	return s
}

// NewMachine makes a join credential for a new server (`machine new`).
func (cl *Client) NewMachine(ctx context.Context, in NewMachineRequest) (NewMachine, error) {
	var out NewMachine
	return out, cl.do(ctx, "POST", "/v1/machines/new", in, &out)
}

// PendingMachines lists the machines waiting to join with a credential.
func (cl *Client) PendingMachines(ctx context.Context) ([]PendingView, error) {
	var out []PendingView
	return out, cl.do(ctx, "GET", "/v1/machines/pending", nil, &out)
}

// CancelPending forgets a pending machine's credential.
func (cl *Client) CancelPending(ctx context.Context, name string) error {
	return cl.do(ctx, "POST", "/v1/machines/pending/cancel", nameRequest{Name: name}, nil)
}
