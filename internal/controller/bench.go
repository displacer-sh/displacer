package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"displacer.sh/displacer/internal/node"
	"displacer.sh/displacer/internal/wire"
)

// benchPings is how many empty round trips a bench times. It keeps the
// fastest, since the others waited on something else.
const benchPings = 5

// BenchResult is what a bench of the link to a node measured.
type BenchResult struct {
	Bytes int64         `json:"bytes"`
	RTT   time.Duration `json:"rtt"`  // the fastest empty round trip
	Up    time.Duration `json:"up"`   // sending Bytes to the node and hearing back
	Down  time.Duration `json:"down"` // asking for Bytes and reading the last of them
	// UDPBuffer is the receive buffer the node's hole-punching socket got,
	// as its kernel reports it; 0 when it can't tell.
	UDPBuffer int `json:"udpBuffer,omitempty"`
}

// Bench measures the link to the node: a few empty round trips, then size
// bytes up and size bytes down, one stream at a time (wire.OpBench). An
// agent without the feature is a wire.FeatureError, as from callFor.
func (r *RemoteNode) Bench(ctx context.Context, size int64) (BenchResult, error) {
	out := BenchResult{Bytes: size}
	if size < 0 || size > wire.BenchMax {
		return out, fmt.Errorf("bench: %d bytes: want 0 to %d", size, int64(wire.BenchMax))
	}
	pr, err := r.get()
	if err != nil {
		return out, err
	}
	if err := r.need(pr, wire.FeatBench); err != nil {
		return out, err
	}
	var res wire.BenchResult
	for range benchPings {
		start := time.Now()
		if err := pr.Send(ctx, wire.OpBench, wire.BenchParams{}, wire.Frame(strings.NewReader("")), &res); err != nil {
			return out, fmt.Errorf("bench: %w", err)
		}
		if d := time.Since(start); out.RTT == 0 || d < out.RTT {
			out.RTT = d
		}
	}
	out.UDPBuffer = res.UDPBuffer

	start := time.Now()
	body := wire.Frame(io.LimitReader(node.BenchData(), size))
	if err := pr.Send(ctx, wire.OpBench, wire.BenchParams{Bytes: size}, body, &res); err != nil {
		return out, fmt.Errorf("bench up: %w", err)
	}
	out.Up = time.Since(start)
	if res.Bytes != size {
		return out, fmt.Errorf("bench up: the node read %d of %d bytes", res.Bytes, size)
	}

	start = time.Now()
	n := &countWriter{}
	if err := pr.Receive(ctx, wire.OpBench, wire.BenchParams{Down: true, Bytes: size}, n, &res); err != nil {
		return out, fmt.Errorf("bench down: %w", err)
	}
	out.Down = time.Since(start)
	if n.n != size {
		return out, errors.New("bench down: the node sent less than asked")
	}
	return out, nil
}

// countWriter counts and drops what it's given.
type countWriter struct{ n int64 }

func (w *countWriter) Write(p []byte) (int, error) {
	w.n += int64(len(p))
	return len(p), nil
}
