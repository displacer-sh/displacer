package mesh

import (
	"io"
	"os"
	"strconv"
	"testing"
	"time"
)

// TestMesh_P2PBench_ReportsThroughput measures one stream echoed over a
// hole-punched link between a laptop and an egress-only agent. It's off
// unless DISPLACER_P2P_BENCH is a byte count. Run it under tc netem on
// Linux to see the link at a given latency and loss.
func TestMesh_P2PBench_ReportsThroughput(t *testing.T) {
	size, _ := strconv.ParseInt(os.Getenv("DISPLACER_P2P_BENCH"), 10, 64)
	if size <= 0 {
		t.Skip("set DISPLACER_P2P_BENCH to a byte count")
	}
	ctx := t.Context()
	hub := newTestNode(t, ctx, "hub", RoleHub, "hubtoken")
	defer hub.Close()
	hubAddr := hub.listen(t, ctx)
	natted := newTestNode(t, ctx, "b", RoleAgent, "btoken")
	defer natted.Close()
	laptop := newTestNode(t, ctx, "laptop", RoleLaptop, "")
	defer laptop.Close()
	for _, n := range []testNode{natted, laptop} {
		if _, err := n.JoinHub(ctx, HubSpec{Addr: hubAddr, Token: "hubtoken"}); err != nil {
			t.Fatal(err)
		}
	}
	laptop.AddLink(LinkSpec{Name: "b", Kind: KindAgent, Fingerprint: natted.id.Fingerprint, Token: "btoken",
		Relays: []string{"hub"}, Dial: true})
	roundTrip(t, ctx, laptop, "b")
	waitPath(t, laptop, "b", PathP2P)
	time.Sleep(time.Second) // the relayed session drains

	for range 3 {
		c, err := laptop.Dial(ctx, "b", "", "p", "svc", 80)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		go func() {
			_, _ = io.CopyN(c, zeros{}, size)
		}()
		n, err := io.CopyN(io.Discard, c, size)
		d := time.Since(start)
		_ = c.Close()
		if err != nil {
			t.Fatalf("after %d bytes: %v", n, err)
		}
		t.Logf("%d MiB echoed in %v: %.1f MB/s", size>>20, d.Round(time.Millisecond), float64(size)/d.Seconds()/1e6)
	}
}

type zeros struct{}

func (zeros) Read(b []byte) (int, error) {
	clear(b)
	return len(b), nil
}
