package node

import (
	"testing"
	"time"

	"displacer.sh/displacer/internal/wire"
)

func TestTicketBook_Take_OnlyTheExpectedTransferOnce(t *testing.T) {
	now := time.Now()
	tr := wire.VolumeTransfer{Project: "demo", Volume: "dx_demo_db", Peer: "laptop", Ticket: "t1"}
	good := wire.VolumeParams{Project: "demo", Volume: "dx_demo_db", Ticket: "t1"}
	tests := []struct {
		name string
		from string
		p    wire.VolumeParams
		at   time.Time
		ok   bool
	}{
		{name: "expected", from: "laptop", p: good, at: now, ok: true},
		{name: "another sender", from: "mallory", p: good, at: now},
		{name: "another volume", from: "laptop", p: wire.VolumeParams{Project: "demo", Volume: "dx_demo_x", Ticket: "t1"}, at: now},
		{name: "wrong ticket", from: "laptop", p: wire.VolumeParams{Project: "demo", Volume: "dx_demo_db", Ticket: "t2"}, at: now},
		{name: "no ticket", from: "laptop", p: wire.VolumeParams{Project: "demo", Volume: "dx_demo_db"}, at: now},
		{name: "expired", from: "laptop", p: good, at: now.Add(ticketTTL + time.Second)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var b ticketBook
			b.add(tr, nil, now)
			_, err := b.take(tt.from, tt.p, tt.at)
			if (err == nil) != tt.ok {
				t.Fatalf("err = %v, want ok %v", err, tt.ok)
			}
			if tt.ok {
				if _, err := b.take(tt.from, tt.p, tt.at); err == nil {
					t.Error("a ticket worked twice")
				}
			}
		})
	}
}

func TestCheckVolume_Names_OnlyTheProjectsOwn(t *testing.T) {
	for v, ok := range map[string]bool{"dx_demo_db": true, "dx_demo.feat_db": false, "dx_other_db": false, "pgdata": false} {
		if err := checkVolume("demo", v); (err == nil) != ok {
			t.Errorf("checkVolume(demo, %s) = %v", v, err)
		}
	}
}

func TestProxyDest_Hold_WaitsUntilReleasedOrClosed(t *testing.T) {
	px := &proxy{}
	px.retarget("box", "demo", true)
	_, _, held := px.dest()
	if held == nil {
		t.Fatal("not held")
	}
	px.retarget("box", "demo", true) // still moving: same wait
	if _, _, again := px.dest(); again != held {
		t.Error("a second hold made a new wait")
	}
	px.retarget("box", "demo", false)
	select {
	case <-held:
	default:
		t.Fatal("release didn't let waiting connections go")
	}
	px.retarget("box", "demo", true)
	_, _, held = px.dest()
	px.close()
	select {
	case <-held:
	default:
		t.Fatal("close didn't let waiting connections go")
	}
}
