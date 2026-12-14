package controller

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"displacer.sh/displacer/internal/wire"
)

func TestReadLogs_Ends_ByHowTheStreamEnds(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		follow bool
		send   []wire.LogRecord
		then   string // after sending: "close" the agent's side, or "cancel" the reader
		want   error
		got    int
	}{
		{"backlog read", false, []wire.LogRecord{{Msg: "a"}, {End: true}}, "", nil, 2},
		{"cut before the end", false, []wire.LogRecord{{Msg: "a"}}, "close", ErrLogCut, 1},
		{"follow, Ctrl-C", true, []wire.LogRecord{{Msg: "a"}, {End: true}, {Msg: "b"}}, "cancel", nil, 3},
		{"follow, session dropped", true, []wire.LogRecord{{End: true}}, "close", ErrLogCut, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			agent, laptop := net.Pipe()
			defer func() { _ = agent.Close() }()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			go func() {
				for _, r := range tt.send {
					if wire.WriteJSONLine(agent, r) != nil {
						return
					}
				}
				switch tt.then {
				case "close":
					_ = agent.Close()
				case "cancel":
					cancel()
				}
			}()
			n := 0
			done := make(chan error, 1)
			go func() { done <- ReadLogs(ctx, laptop, tt.follow, func(wire.LogRecord) error { n++; return nil }) }()
			select {
			case err := <-done:
				if !errors.Is(err, tt.want) || (err == nil) != (tt.want == nil) {
					t.Fatalf("ReadLogs = %v, want %v", err, tt.want)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("ReadLogs didn't return")
			}
			if n != tt.got {
				t.Fatalf("read %d records, want %d", n, tt.got)
			}
		})
	}
}
