package tunnel

import (
	"net"
	"testing"

	"displacer.sh/displacer/internal/wire"
)

func TestReachedAs_Table_KeepsOnlyHostNames(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", ""},
		{"studio.local", "studio.local"},
		{"Studio.Local.", "studio.local"},
		{"box-1.example.com", "box-1.example.com"},
		{"192.168.5.1", ""},
		{"fd00::1", ""},
		{"localhost", ""},
		{"app.localhost", ""},
		{"bad_name.local", ""},
		{"-lead.example.com", ""},
		{"two..dots", ""},
	}
	for _, tt := range tests {
		if got := reachedAs(tt.in); got != tt.want {
			t.Errorf("reachedAs(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestHostName_Table_NamesOnly(t *testing.T) {
	tests := []struct{ in, want string }{
		{"studio.local:7443", "studio.local"},
		{"192.168.5.1:7443", ""},
		{"[fd00::1]:7443", ""},
		{"no-port", ""},
	}
	for _, tt := range tests {
		if got := hostName(tt.in); got != tt.want {
			t.Errorf("hostName(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// TestClient_ServerName_ServerLearnsIt dials by IP with a server name set,
// as DialTCP does for a named address. The server's Peer carries the name
// in its normal form.
func TestClient_ServerName_ServerLearnsIt(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := newID(t)
	cfg := ServerConfig{Identity: server, Name: "agent", Token: "tok",
		Authorize: func(wire.Hello, string, bool) (Auth, error) { return Auth{Kind: "controller"}, nil }}
	got := make(chan string, 1)
	go func() {
		_ = Listen(t.Context(), ln, cfg, func(p *Peer) { got <- p.ReachedAs; _ = p.Close() })
	}()
	p, err := DialTCP(t.Context(), ln.Addr().String(), ClientConfig{Identity: newID(t), Fingerprint: server.Fingerprint,
		Token: "tok", Node: "laptop", ServerName: "Studio.Local."})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	if name := <-got; name != "studio.local" {
		t.Errorf("ReachedAs = %q, want studio.local", name)
	}
}
