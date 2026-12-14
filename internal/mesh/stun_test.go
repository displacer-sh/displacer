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
