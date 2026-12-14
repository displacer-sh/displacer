package agentlog

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"displacer.sh/displacer/internal/wire"
)

var t0 = time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)

func rec(i int, level string) wire.LogRecord {
	return wire.LogRecord{Time: t0.Add(time.Duration(i) * time.Second), Level: level, Msg: fmt.Sprintf("m%d", i)}
}

func msgs(rs []wire.LogRecord) string {
	var b []string
	for _, r := range rs {
		b = append(b, r.Msg)
	}
	return strings.Join(b, ",")
}

func TestStoreKeep_Bounds_OldestDropped(t *testing.T) {
	t.Parallel()
	big := strings.Repeat("x", 1000)
	tests := []struct {
		name     string
		o        Options
		add      int
		msg      string
		wantN    int
		wantLast string
	}{
		{"under both caps", Options{Max: 10, MaxBytes: 1 << 20}, 5, "", 5, "m4"},
		{"count cap", Options{Max: 3, MaxBytes: 1 << 20}, 10, "", 3, "m9"},
		{"byte cap", Options{Max: 100, MaxBytes: 3500}, 10, big, 3, "m9"},
		{"one record over the byte cap is still kept", Options{Max: 10, MaxBytes: 100}, 2, big, 1, "m1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := Open(tt.o)
			for i := range tt.add {
				r := rec(i, "INFO")
				if tt.msg != "" {
					r.Attrs = []wire.LogAttr{{Key: "k", Value: tt.msg}}
				}
				s.Add(r)
			}
			got := s.Read(Query{})
			if len(got) != tt.wantN || got[len(got)-1].Msg != tt.wantLast {
				t.Fatalf("kept %d ending %s, want %d ending %s", len(got), got[len(got)-1].Msg, tt.wantN, tt.wantLast)
			}
			if s.size > tt.o.MaxBytes && s.n > 1 {
				t.Fatalf("size %d over the cap %d", s.size, tt.o.MaxBytes)
			}
		})
	}
}

func TestQueryOf_Params_Filtered(t *testing.T) {
	t.Parallel()
	s, _ := Open(Options{Max: 100})
	levels := []string{"DEBUG", "INFO", "WARN", "ERROR", "INFO", "WARN"}
	for i, l := range levels {
		s.Add(rec(i, l))
	}
	now := t0.Add(10 * time.Second)
	tests := []struct {
		name    string
		p       wire.AgentLogsParams
		want    string
		wantErr bool
	}{
		{"everything", wire.AgentLogsParams{}, "m0,m1,m2,m3,m4,m5", false},
		{"warn and up", wire.AgentLogsParams{Level: "warn"}, "m2,m3,m5", false},
		{"error", wire.AgentLogsParams{Level: "ERROR"}, "m3", false},
		{"tail", wire.AgentLogsParams{Tail: 2}, "m4,m5", false},
		{"tail after the level", wire.AgentLogsParams{Tail: 2, Level: "warn"}, "m3,m5", false},
		{"since a time", wire.AgentLogsParams{Since: t0.Add(3 * time.Second)}, "m3,m4,m5", false},
		{"within, by the agent's clock", wire.AgentLogsParams{Within: 6 * time.Second}, "m4,m5", false},
		{"the later of since and within", wire.AgentLogsParams{Since: t0.Add(5 * time.Second), Within: time.Hour}, "m5", false},
		{"a level that isn't one", wire.AgentLogsParams{Level: "loud"}, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q, err := QueryOf(tt.p, now)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v", err)
			}
			if err != nil {
				return
			}
			if got := msgs(s.Read(q)); got != tt.want {
				t.Fatalf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestFollow_Modes_BacklogEndThenLive(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		follow bool
		cancel bool  // cancel ctx after the live record
		emitAt int   // emit fails on this call; 0 never
		want   error // what Follow returns
		live   bool  // a live record is expected
	}{
		{"backlog only", false, false, 0, nil, false},
		{"follow until cancelled", true, true, 0, nil, true},
		{"the reader went away", true, false, 3, errGone, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := Open(Options{Max: 10})
			s.Add(rec(0, "INFO"))
			s.Add(rec(1, "DEBUG"))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var got []wire.LogRecord
			calls := 0
			emit := func(r wire.LogRecord) error {
				calls++
				if calls == tt.emitAt {
					return errGone
				}
				got = append(got, r)
				if r.End && tt.follow {
					go s.Add(rec(2, "WARN"))
				}
				if r.Msg == "m2" && tt.cancel {
					cancel()
				}
				return nil
			}
			done := make(chan error, 1)
			go func() { done <- s.Follow(ctx, Query{Min: slog.LevelInfo}, tt.follow, emit) }()
			select {
			case err := <-done:
				if !errors.Is(err, tt.want) {
					t.Fatalf("Follow = %v, want %v", err, tt.want)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("Follow didn't return")
			}
			if got[0].Msg != "m0" || !got[1].End {
				t.Fatalf("backlog = %+v", got)
			}
			if tt.live && tt.want == nil && (len(got) != 3 || got[2].Msg != "m2") {
				t.Fatalf("live = %+v", got)
			}
			if len(s.subs) != 0 {
				t.Fatal("a follower is still subscribed")
			}
		})
	}
}

var errGone = errors.New("gone")

func TestFollow_SlowReader_ToldWhatItMissed(t *testing.T) {
	t.Parallel()
	s, _ := Open(Options{Max: 10})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ended := make(chan struct{})
	release := make(chan struct{})
	var got []wire.LogRecord
	emit := func(r wire.LogRecord) error {
		if r.End {
			close(ended)
			<-release
			return nil
		}
		got = append(got, r)
		if len(got) == followBuffer+1 {
			cancel()
		}
		return nil
	}
	done := make(chan error, 1)
	go func() { done <- s.Follow(ctx, Query{}, true, emit) }()
	<-ended
	for i := range followBuffer + 5 {
		s.Add(rec(i, "INFO"))
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got[0].Dropped != 5 {
		t.Fatalf("first = %+v, want 5 dropped", got[0])
	}
}
