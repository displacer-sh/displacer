package mesh

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

func TestLinks_Unreachable_KeepsWhy(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	laptop := newTestNode(t, ctx, "laptop", RoleLaptop, "")
	defer laptop.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0") // a port nothing listens on once closed
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	laptop.AddLink(LinkSpec{Name: "devbox", Kind: KindAgent, Fingerprint: "x", Token: "t", Addrs: []string{addr},
		Relays: []string{"hub"}, Dial: true})
	for ctx.Err() == nil {
		ls := laptop.Links()
		if len(ls) == 1 && len(ls[0].Attempts) == 2 {
			l := ls[0]
			if l.Connected || l.WasUp || l.DownSince.IsZero() {
				t.Errorf("state %+v", l)
			}
			if a := l.Attempts[0]; a.Addr != addr || !strings.Contains(a.Err, "refused") {
				t.Errorf("direct attempt %+v", a)
			}
			if a := l.Attempts[1]; a.Via != "hub" || !strings.Contains(a.Err, "node hub is not connected") {
				t.Errorf("relay attempt %+v", a)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no attempts recorded: %+v", laptop.Links())
}

func TestLinkInfo_DownLinks_ConnectingOnlyWhileNew(t *testing.T) {
	t.Parallel()
	now := time.Now()
	tests := []struct {
		name string
		l    link
		want bool
	}{
		{"just added", link{downSince: now}, true},
		{"added a while ago", link{downSince: now.Add(-2 * ConnectGrace)}, false},
		{"was up, now down", link{downSince: now, wasUp: true}, false},
		{"up", link{sessions: []*session{{path: PathDirect}}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.l.info().Connecting; got != tt.want {
				t.Errorf("Connecting = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAttempt_String_SaysWhereAndWhy(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		a    Attempt
		want string
	}{
		{"direct", Attempt{Addr: "203.0.113.7:7443", Err: "connection refused"}, "203.0.113.7:7443: connection refused"},
		{"relayed", Attempt{Via: "hub", Err: "node hub is not connected"}, "via hub: node hub is not connected"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.a.String(); got != tt.want {
				t.Errorf("String() = %q, want %q", got, tt.want)
			}
		})
	}
}
