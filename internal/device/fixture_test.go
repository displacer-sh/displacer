package device

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

var quiet = slog.New(slog.DiscardHandler)

// pushes records what a device pushed, by TLS fingerprint.
type pushes struct {
	mu   sync.Mutex
	got  map[string][]any // fp -> params
	wake chan struct{}
}

func newPushes() *pushes { return &pushes{got: map[string][]any{}, wake: make(chan struct{}, 100)} }

func (p *pushes) push(_ context.Context, fp, method string, params any) error {
	p.mu.Lock()
	p.got[fp] = append(p.got[fp], params)
	p.mu.Unlock()
	select {
	case p.wake <- struct{}{}:
	default:
	}
	return nil
}

// waitFor waits until a push to fp satisfies ok.
func (p *pushes) waitFor(t *testing.T, fp string, ok func(any) bool) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		p.mu.Lock()
		for _, v := range p.got[fp] {
			if ok(v) {
				p.mu.Unlock()
				return
			}
		}
		p.mu.Unlock()
		select {
		case <-p.wake:
		case <-deadline:
			t.Fatal("no such push")
		}
	}
}

func identity(t *testing.T) *tunnel.Identity {
	t.Helper()
	id, err := tunnel.LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// openDevice opens a device in dir with a fresh identity.
func openDevice(t *testing.T, dir string, id *tunnel.Identity, o Options) *Device {
	t.Helper()
	o.Dir, o.Identity, o.Log = dir, id, quiet
	if o.Name == "" {
		o.Name = "laptop"
	}
	d, err := Open(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}

// soloDevice is a device that made a team of one.
func soloDevice(t *testing.T, p *pushes) *Device {
	t.Helper()
	o := Options{}
	if p != nil {
		o.Push = p.push
	}
	d := openDevice(t, t.TempDir(), identity(t), o)
	if err := d.Create(t.Context(), CreateOptions{Name: "personal", Identity: "olive@acme.dev"}); err != nil {
		t.Fatal(err)
	}
	return d
}

// fakeMachine is a machine that isn't in a team yet: a mesh node whose
// token is its join code, answering enroll.offer and taking ctl.records.
type fakeMachine struct {
	name string
	id   *tunnel.Identity
	key  trust.Key
	addr string
	mu   sync.Mutex
	recs []trust.Record
}

func newFakeMachine(t *testing.T, name, code string) *fakeMachine {
	t.Helper()
	f := &fakeMachine{name: name, id: identity(t)}
	var err error
	if f.key, err = trust.NewKey(); err != nil {
		t.Fatal(err)
	}
	ctl := []string{mesh.KindController}
	m := mesh.New(t.Context(), mesh.Config{Name: name, Identity: f.id, Role: mesh.RoleAgent, Token: code, Log: quiet,
		RPCs: map[string]mesh.RPC{
			wire.MEnrollOffer: {From: ctl, Serve: func(context.Context, *tunnel.Peer, json.RawMessage) (any, error) {
				return wire.EnrollOffer{Name: name, Key: f.key.Public(), TLS: f.id.Fingerprint, Words: trust.Words(f.key.Public())}, nil
			}},
			wire.MCtlRecords: {From: ctl, Serve: func(_ context.Context, _ *tunnel.Peer, params json.RawMessage) (any, error) {
				var in wire.CtlRecords
				if err := json.Unmarshal(params, &in); err != nil {
					return nil, err
				}
				f.mu.Lock()
				f.recs = append(f.recs, in.Records...)
				f.mu.Unlock()
				return nil, nil
			}},
		}})
	t.Cleanup(m.Close)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = m.Listen(t.Context(), ln) }()
	f.addr = ln.Addr().String()
	return f
}

// add enrolls f into d's team through the solo flow.
func (f *fakeMachine) add(t *testing.T, d *Device, code string, tags ...string) MachineInfo {
	t.Helper()
	of, err := d.OfferMachine(t.Context(), f.name, f.addr, code)
	if err != nil {
		t.Fatal(err)
	}
	if !of.Key.Equal(f.key.Public()) || of.TLS != f.id.Fingerprint {
		t.Fatalf("offer %+v is not the machine's", of)
	}
	mi, err := d.ConfirmMachine(t.Context(), f.name, tags)
	if err != nil {
		t.Fatal(err)
	}
	return mi
}

// peerWithFP is a session as an RPC handler sees it.
func peerWithFP(fp string) *tunnel.Peer { return &tunnel.Peer{Name: "node", Fingerprint: fp} }

func (f *fakeMachine) records() []trust.Record {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]trust.Record(nil), f.recs...)
}
