package node

import (
	"io"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/policy"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

func TestServeBench_Directions_CarryWhatWasAsked(t *testing.T) {
	_, d := newFakeDocker(t)
	r := New(d, "box", nil, Options{Owned: true, OwnerOf: func(*tunnel.Peer) string { return alice },
		UDPBuffer: func() int { return 425984 }})
	dev, _ := link(t, r)
	tests := []struct {
		name    string
		p       wire.BenchParams
		wantErr string
	}{
		{"empty round trip", wire.BenchParams{}, ""},
		{"up", wire.BenchParams{Bytes: 3<<20 + 7}, ""},
		{"down", wire.BenchParams{Down: true, Bytes: 3<<20 + 7}, ""},
		{"down, empty", wire.BenchParams{Down: true}, ""},
		{"too much", wire.BenchParams{Down: true, Bytes: wire.BenchMax + 1}, "want 0 to"},
		{"less than nothing", wire.BenchParams{Bytes: -1}, "want 0 to"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var res wire.BenchResult
			var err error
			var got int64
			if tt.p.Down {
				w := writerFunc(func(b []byte) (int, error) { got += int64(len(b)); return len(b), nil })
				err = dev.Receive(t.Context(), wire.OpBench, tt.p, w, &res)
			} else {
				size := max(tt.p.Bytes, 0)
				err = dev.Send(t.Context(), wire.OpBench, tt.p, wire.Frame(io.LimitReader(BenchData(), size)), &res)
				got = size
			}
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if res.Bytes != tt.p.Bytes || got != tt.p.Bytes {
				t.Fatalf("node says %d, caller got %d, want %d", res.Bytes, got, tt.p.Bytes)
			}
			if res.UDPBuffer != 425984 {
				t.Fatalf("udp buffer = %d", res.UDPBuffer)
			}
		})
	}
}

func TestHandler_Bench_NeedsRun(t *testing.T) {
	_, d := newFakeDocker(t)
	a := &asker{refuse: func(Op) bool { return true }}
	r := New(d, "box", nil, Options{Owned: true, OwnerOf: func(*tunnel.Peer) string { return alice }, Authorize: a.authorize})
	dev, _ := link(t, r)
	err := dev.Send(t.Context(), wire.OpBench, wire.BenchParams{}, wire.Frame(strings.NewReader("")), nil)
	if err == nil || err.Error() != errPolicy.Error() {
		t.Fatalf("err = %v, want the refusal", err)
	}
	if got := a.take(); len(got) != 1 || got[0].Capability != policy.Run || got[0].Action != wire.OpBench {
		t.Fatalf("asked %+v", got)
	}
}

// writerFunc is a function as an io.Writer.
type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }
