package device

import (
	"context"
	"os"
	"path/filepath"
	"sync"

	"displacer.sh/displacer/internal/control"
	"displacer.sh/displacer/internal/controlstore"
	"displacer.sh/displacer/internal/trust"
)

// embedded is a team of one's control plane, run inside the daemon with
// no listener: the device calls it in process (control.Server.Local), and
// it reaches machines through the daemon's mesh (Options.Push).
type embedded struct {
	key   trust.Key
	store *controlstore.Store
	srv   *control.Server

	// mu is held for reading by each call in flight, and for writing by
	// close, which waits for those calls and then refuses the rest.
	mu     sync.RWMutex
	closed bool
}

// openEmbedded opens the control plane kept in dir (control/: its key and
// database; the directory is 0700, so the database's side files are
// private too). Certificates last control.SoloCertTTL, so machines keep
// working while the laptop sleeps.
func openEmbedded(ctx context.Context, dir string, o Options) (*embedded, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	key, err := trust.LoadOrCreateKey(filepath.Join(dir, controlKey))
	if err != nil {
		return nil, err
	}
	store, err := controlstore.Open(ctx, filepath.Join(dir, controlDB))
	if err != nil {
		return nil, err
	}
	srv, err := control.New(ctx, control.Options{Store: store, Key: key, Name: o.Name,
		CertTTL: control.SoloCertTTL, Now: o.Now, Log: o.Log.With("part", "control"), Push: o.Push})
	if err != nil {
		_ = store.Close()
		return nil, err
	}
	return &embedded{key: key, store: store, srv: srv}, nil
}

// caller calls the control plane in process as the device with TLS
// fingerprint fp named name. Once it is closed, calls get [ErrNoTeam].
func (e *embedded) caller(fp, name string) control.Client {
	return control.Client{C: embeddedCaller{e: e, c: e.srv.Local(fp, name)}}
}

// embeddedCaller is the Caller [embedded.caller] returns.
type embeddedCaller struct {
	e *embedded
	c control.Caller
}

// Call runs the call unless the control plane is closed, which waits
// for it.
func (c embeddedCaller) Call(ctx context.Context, method string, params, result any) error {
	c.e.mu.RLock()
	defer c.e.mu.RUnlock()
	if c.e.closed {
		return ErrNoTeam
	}
	return c.c.Call(ctx, method, params, result)
}

// close waits for calls in flight, then stops the control plane and
// closes its database.
func (e *embedded) close() {
	e.mu.Lock()
	e.closed = true
	e.mu.Unlock()
	e.srv.Close()
	_ = e.store.Close()
}
