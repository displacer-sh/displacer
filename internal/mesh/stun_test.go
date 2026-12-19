package mesh

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/pion/stun/v4"
)

func TestServeSTUN_BindingRequest_AnswersSourceAddress(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- ServeSTUN(ctx, pc) }()

	c, err := net.DialUDP("udp4", nil, pc.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if _, err := c.Write([]byte("not stun")); err != nil {
		t.Fatal(err)
	}
	req := stun.MustBuild(stun.TransactionID, stun.BindingRequest)
	if _, err := c.Write(req.Raw); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	buf := make([]byte, 1500)
	n, err := c.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	res := &stun.Message{Raw: buf[:n]}
	if err := res.Decode(); err != nil {
		t.Fatal(err)
	}
	var got stun.XORMappedAddress
	if err := got.GetFrom(res); err != nil {
		t.Fatal(err)
	}
	local := c.LocalAddr().(*net.UDPAddr)
	if res.Type != stun.BindingSuccess || res.TransactionID != req.TransactionID ||
		!got.IP.Equal(local.IP) || got.Port != local.Port {
		t.Errorf("response %v mapped %v, want success for %v", res.Type, got, local)
	}

	cancel()
	if err := <-done; err != nil {
		t.Errorf("ServeSTUN after ctx ended = %v, want nil", err)
	}
}

// TestServeSTUN_AskedOnSecondAddress_AnswersFromIt asks a hub listening on
// every address at 127.0.0.2. The route back to the client picks 127.0.0.1,
// and a client connected to 127.0.0.2 drops an answer from there, as a node
// drops one from a droplet's own IP when it asked the reserved IP. Linux
// routes all of 127/8 to loopback; elsewhere 127.0.0.2 may not exist.
func TestServeSTUN_AskedOnSecondAddress_AnswersFromIt(t *testing.T) {
	t.Parallel()
	probe, err := net.ListenPacket("udp4", "127.0.0.2:0")
	if err != nil {
		t.Skip("127.0.0.2 isn't a local address here:", err)
	}
	_ = probe.Close()
	for _, network := range []string{"udp4", "udp"} {
		t.Run(network, func(t *testing.T) {
			t.Parallel()
			pc, err := net.ListenPacket(network, ":0")
			if err != nil {
				t.Skip(err)
			}
			go func() { _ = ServeSTUN(t.Context(), pc) }()
			port := pc.LocalAddr().(*net.UDPAddr).Port
			c, err := net.DialUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)},
				&net.UDPAddr{IP: net.IPv4(127, 0, 0, 2), Port: port})
			if err != nil {
				t.Skip(err)
			}
			defer func() { _ = c.Close() }()
			req := stun.MustBuild(stun.TransactionID, stun.BindingRequest)
			if _, err := c.Write(req.Raw); err != nil {
				t.Skip(err)
			}
			_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
			buf := make([]byte, 1500)
			n, err := c.Read(buf)
			if err != nil {
				t.Fatalf("no answer from 127.0.0.2: %v", err)
			}
			res := &stun.Message{Raw: buf[:n]}
			if err := res.Decode(); err != nil || res.TransactionID != req.TransactionID {
				t.Fatalf("answer %v, err %v", res, err)
			}
		})
	}
}
