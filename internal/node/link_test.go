package node

import (
	"context"
	"net"
	"testing"

	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// link connects a new device, as a controller, to r over a real tunnel
// session served by r.Handler, and returns the device's side of it and
// the device's certificate fingerprint.
func link(t *testing.T, r *Runtime) (*tunnel.Peer, string) {
	t.Helper()
	a, b := net.Pipe()
	srvID, err := tunnel.LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	devID, err := tunnel.LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	type accepted struct {
		p   *tunnel.Peer
		err error
	}
	got := make(chan accepted, 1)
	go func() {
		p, err := tunnel.Server(b, tunnel.ServerConfig{Identity: srvID, Name: r.Name,
			Authorize: func(_ wire.Hello, fp string, _ bool) (tunnel.Auth, error) {
				return tunnel.Auth{Kind: "controller", Owner: tunnel.OwnerID(fp)}, nil
			}})
		got <- accepted{p, err}
	}()
	dev, err := tunnel.Client(context.Background(), a, tunnel.ClientConfig{Identity: devID, Fingerprint: srvID.Fingerprint, Node: "laptop"})
	if err != nil {
		t.Fatal(err)
	}
	s := <-got
	if s.err != nil {
		t.Fatal(s.err)
	}
	served := make(chan struct{})
	go func() {
		s.p.Serve(r.Handler())
		close(served)
	}()
	t.Cleanup(func() {
		_ = dev.Close()
		_ = s.p.Close()
		<-served
	})
	return dev, devID.Fingerprint
}
