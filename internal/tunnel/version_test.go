package tunnel

import (
	"context"
	"net"
	"slices"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/wire"
)

// listenVersioned runs a server that sends v (nil: this build's) and
// hands each accepted peer to got.
func listenVersioned(t *testing.T, server *Identity, v *wire.Version, got chan<- *Peer) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	cfg := ServerConfig{Identity: server, Name: "agent", Token: "tok", Version: v,
		Authorize: func(wire.Hello, string, bool) (Auth, error) { return Auth{}, nil }}
	go func() { _ = Listen(ctx, ln, cfg, func(p *Peer) { got <- p }) }()
	return ln.Addr().String()
}

func TestHandshake_Versions_EachSideKeepsTheOthers(t *testing.T) {
	legacy := wire.Version{}
	newer := wire.Version{Build: "9.0.0", Proto: wire.Proto, MinProto: wire.MinProto, Features: []string{"stats", "teleport"}}
	tests := []struct {
		name           string
		client, server *wire.Version
	}{
		{"both this build", nil, nil},
		{"client from before versions", &legacy, nil},
		{"server from before versions", nil, &legacy},
		{"newer server", nil, &newer},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := newID(t)
			got := make(chan *Peer, 1)
			addr := listenVersioned(t, server, tt.server, got)
			p, err := DialTCP(context.Background(), addr, ClientConfig{Identity: newID(t), Fingerprint: server.Fingerprint,
				Token: "tok", Node: "laptop", Version: tt.client})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = p.Close() }()
			sp := <-got
			defer func() { _ = sp.Close() }()
			if want := ours(tt.server); !sameVersion(p.Version, want) {
				t.Errorf("client kept %+v, want %+v", p.Version, want)
			}
			if want := ours(tt.client); !sameVersion(sp.Version, want) {
				t.Errorf("server kept %+v, want %+v", sp.Version, want)
			}
		})
	}
}

func sameVersion(a, b wire.Version) bool {
	return a.Build == b.Build && a.Proto == b.Proto && a.MinProto == b.MinProto && slices.Equal(a.Features, b.Features)
}

func TestHandshake_OutsideWindow_RefusedNamingTheNodeToUpdate(t *testing.T) {
	old := wire.Version{Build: "0.1.0", Proto: 1, MinProto: 1}
	next := wire.Version{Build: "3.0.0", Proto: 3, MinProto: 2}
	tests := []struct {
		name           string
		client, server *wire.Version
		update         string
	}{
		{"server too new for the client", &old, &next, "update displacer on laptop"},
		{"client too new for the server", &next, &old, "update displacer on agent"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := newID(t)
			got := make(chan *Peer, 1)
			addr := listenVersioned(t, server, tt.server, got)
			p, err := DialTCP(context.Background(), addr, ClientConfig{Identity: newID(t), Fingerprint: server.Fingerprint,
				Token: "tok", Node: "laptop", Version: tt.client})
			if err == nil {
				_ = p.Close()
				t.Fatal("a link outside the window was accepted")
			}
			if !strings.Contains(err.Error(), tt.update) || !strings.Contains(err.Error(), "share no protocol level") {
				t.Errorf("err = %v, want it to say %q", err, tt.update)
			}
		})
	}
}

func TestServerHello_ClientFromBeforeVersionsOutsideWindow_ServerRefuses(t *testing.T) {
	// An old client doesn't check the window, so the server must, and its
	// reply tells the client which node to update.
	server := wire.Version{Build: "3.0.0", Proto: 3, MinProto: 2}
	id := newID(t)
	a, b := net.Pipe()
	go func() { _ = wire.WriteJSONLine(b, wire.Hello{Node: "laptop"}) }() // sends no version
	errc := make(chan error, 1)
	go func() {
		_, _, err := serverHello(a, ServerConfig{Identity: id, Name: "agent", Version: &server,
			Authorize: func(wire.Hello, string, bool) (Auth, error) { return Auth{}, nil }}, "fp")
		errc <- err
	}()
	var reply wire.HelloReply
	if err := wire.ReadJSONLine(b, &reply); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(reply.Error, "update displacer on laptop") {
		t.Errorf("reply error = %q, want it to name laptop", reply.Error)
	}
	if err := <-errc; err == nil {
		t.Error("the server accepted the client")
	}
}

func TestClientHello_ServerFromBeforeVersionsOutsideWindow_ClientRefuses(t *testing.T) {
	// An old server doesn't check the window, so the client must.
	client := wire.Version{Build: "3.0.0", Proto: 3, MinProto: 2}
	a, b := net.Pipe()
	go func() {
		var h wire.Hello
		_ = wire.ReadJSONLine(b, &h)
		_ = wire.WriteJSONLine(b, wire.HelloReply{Node: "agent"}) // sends no version
	}()
	_, err := clientHello(a, ClientConfig{Identity: newID(t), Node: "laptop", Version: &client})
	if err == nil || !strings.Contains(err.Error(), "update displacer on agent") {
		t.Errorf("err = %v, want a refusal naming agent", err)
	}
}
