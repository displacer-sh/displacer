package device

import (
	"context"
	"os"
	"path/filepath"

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

// close stops the control plane and closes its database.
func (e *embedded) close() {
	e.srv.Close()
	_ = e.store.Close()
}
