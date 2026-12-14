package tunnel

import (
	"context"
	"crypto/tls"
	"net"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/wire"
)

func newID(t *testing.T) *Identity {
	t.Helper()
	id, err := LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// impostor accepts one TLS connection with its own certificate, records the
// Hello line it is sent, and says yes to it: a hub or LAN attacker that a
// first pairing trusts on first use.
func impostor(t *testing.T, id *Identity) (addr string, hello <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	got := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		tc := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{id.Cert}, ClientAuth: tls.RequireAnyClientCert})
		defer func() { _ = tc.Close() }()
		var raw []byte
		b := make([]byte, 1)
		for {
			if _, err := tc.Read(b); err != nil || b[0] == '\n' {
				break
			}
			raw = append(raw, b[0])
		}
		got <- string(raw)
		_ = wire.WriteJSONLine(tc, wire.HelloReply{Node: "devbox"})
		_, _ = tc.Read(make([]byte, 1)) // hold the connection until the client is done
	}()
	return ln.Addr().String(), got
}

func TestClient_ImpostorWithoutToken_LearnsNothingAndIsRefused(t *testing.T) {
	ctx := context.Background()
	fake := newID(t)
	addr, hello := impostor(t, fake)
	const token = "the-real-agents-token"

	// The laptop pins whatever answered, as pairing does on first use.
	p, err := DialTCP(ctx, addr, ClientConfig{Identity: newID(t), Fingerprint: fake.Fingerprint, Token: token, Node: "laptop"})
	if err == nil {
		_ = p.Close()
		t.Error("the client accepted a node that doesn't know the token")
	}
	if h := <-hello; strings.Contains(h, token) {
		t.Errorf("the impostor was sent the token: %s", h)
	}
}

func TestServer_TokenShown_ProofOrOlderClientsToken(t *testing.T) {
	ctx := context.Background()
	server, client := newID(t), newID(t)
	const token = "tok"
	tests := []struct {
		name      string
		hello     func() wire.Hello
		wantOK    bool
		wantProof bool
	}{
		{"proof", func() wire.Hello {
			return wire.Hello{Node: "c", Proof: proof(token, "client", client.Fingerprint, server.Fingerprint)}
		}, true, true},
		{"older client's token", func() wire.Hello { return wire.Hello{Node: "c", Token: token} }, true, true},
		{"proof for another server", func() wire.Hello {
			return wire.Hello{Node: "c", Proof: proof(token, "client", client.Fingerprint, client.Fingerprint)}
		}, false, false},
		{"server's own proof replayed", func() wire.Hello {
			return wire.Hello{Node: "c", Proof: proof(token, "server", client.Fingerprint, server.Fingerprint)}
		}, false, false},
		{"wrong token", func() wire.Hello { return wire.Hello{Node: "c", Token: "nope"} }, false, false},
		{"nothing", func() wire.Hello { return wire.Hello{Node: "c"} }, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, b := net.Pipe()
			var gotOK bool
			go func() {
				p, err := Server(a, ServerConfig{Identity: server, Name: "s", Token: token,
					Authorize: func(_ wire.Hello, _ string, ok bool) (Auth, error) { gotOK = ok; return Auth{}, nil }})
				if err == nil {
					_ = p.Close()
				}
			}()
			tc := tls.Client(b, &tls.Config{InsecureSkipVerify: true, Certificates: []tls.Certificate{client.Cert}}) //nolint:gosec // a test client
			defer func() { _ = tc.Close() }()
			if err := tc.HandshakeContext(ctx); err != nil {
				t.Fatal(err)
			}
			if err := wire.WriteJSONLine(tc, tt.hello()); err != nil {
				t.Fatal(err)
			}
			var reply wire.HelloReply
			if err := wire.ReadJSONLine(tc, &reply); err != nil {
				t.Fatal(err)
			}
			if gotOK != tt.wantOK {
				t.Errorf("tokenOK = %v, want %v", gotOK, tt.wantOK)
			}
			wantProof := proof(token, "server", client.Fingerprint, server.Fingerprint)
			if (reply.Proof == wantProof) != tt.wantProof {
				t.Errorf("reply proof = %q, want proof %v", reply.Proof, tt.wantProof)
			}
		})
	}
}

func TestServer_BadNodeName_Refused(t *testing.T) {
	ctx := context.Background()
	server := newID(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg := ServerConfig{Identity: server, Name: "s", Token: "tok",
		Authorize: func(wire.Hello, string, bool) (Auth, error) { return Auth{}, nil }}
	go func() { _ = Listen(ctx, ln, cfg, func(p *Peer) { _ = p.Close() }) }()
	t.Cleanup(func() { _ = ln.Close() })

	for _, name := range []string{"", "s", "a/b", "../x", strings.Repeat("a", MaxNameLen+1), "-x", "line\nbreak"} {
		p, err := DialTCP(ctx, ln.Addr().String(), ClientConfig{Identity: newID(t), Fingerprint: server.Fingerprint, Token: "tok", Node: name})
		if err == nil {
			_ = p.Close()
			t.Errorf("name %q was accepted", name)
		}
	}
	p, err := DialTCP(ctx, ln.Addr().String(), ClientConfig{Identity: newID(t), Fingerprint: server.Fingerprint, Token: "tok", Node: "Alices-mbp.local_2"})
	if err != nil {
		t.Fatalf("a good name was refused: %v", err)
	}
	_ = p.Close()
}

func TestValidName_Names_DockerSafeOnly(t *testing.T) {
	tests := []struct {
		name string
		want bool
	}{
		{"devbox", true}, {"pg-box", true}, {"a.b_c", true}, {"9", true},
		{"", false}, {".x", false}, {"a b", false}, {"a:b", false}, {"é", false},
		{strings.Repeat("x", MaxNameLen), true}, {strings.Repeat("x", MaxNameLen+1), false},
	}
	for _, tt := range tests {
		if got := ValidName(tt.name); got != tt.want {
			t.Errorf("ValidName(%q) = %v, want %v", tt.name, got, tt.want)
		}
	}
}
