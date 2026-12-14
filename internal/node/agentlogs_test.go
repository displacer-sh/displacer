package node

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// fakeLogs sends one record, an End, then with Follow one more record
// and waits for ctx.
func fakeLogs(ctx context.Context, p wire.AgentLogsParams, emit func(wire.LogRecord) error) error {
	if err := emit(wire.LogRecord{Msg: "old", Level: "INFO"}); err != nil {
		return err
	}
	if err := emit(wire.LogRecord{End: true}); err != nil || !p.Follow {
		return err
	}
	if err := emit(wire.LogRecord{Msg: "new", Level: "WARN"}); err != nil {
		return err
	}
	<-ctx.Done()
	return nil
}

func TestServeAgentLogs_Callers_AnsweredOrRefused(t *testing.T) {
	tests := []struct {
		name    string
		person  string
		hook    func(context.Context, wire.AgentLogsParams, func(wire.LogRecord) error) error
		p       wire.AgentLogsParams
		wantErr string   // "": the records come
		want    []string // messages, "end" for the End marker
	}{
		{"backlog", "aaaaaaaaaaaa", fakeLogs, wire.AgentLogsParams{Tail: 5}, "", []string{"old", "end"}},
		{"follow", "aaaaaaaaaaaa", fakeLogs, wire.AgentLogsParams{Follow: true}, "", []string{"old", "end", "new"}},
		{"another machine", "", fakeLogs, wire.AgentLogsParams{}, "only a person's device", nil},
		{"no log kept", "aaaaaaaaaaaa", nil, wire.AgentLogsParams{}, "keeps no log", nil},
		{"a level that isn't one", "aaaaaaaaaaaa", fakeLogs, wire.AgentLogsParams{Level: "loud"}, "want debug", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := New(nil, "n", nil, Options{Owned: true, AgentLogs: tt.hook})
			params, _ := json.Marshal(tt.p)
			agent, caller := net.Pipe()
			done := make(chan struct{})
			go func() {
				r.serveAgentLogs(t.Context(), tt.person, wire.Header{Op: wire.OpAgentLogs, Params: params}, agent)
				close(done)
			}()
			var resp wire.Response
			if err := wire.ReadJSONLine(caller, &resp); err != nil {
				t.Fatal(err)
			}
			if tt.wantErr != "" {
				if !strings.Contains(resp.Error, tt.wantErr) {
					t.Fatalf("error = %q, want %q", resp.Error, tt.wantErr)
				}
				waitDone(t, done)
				return
			}
			var got []string
			for range tt.want {
				var rec wire.LogRecord
				if err := wire.ReadJSONLine(caller, &rec); err != nil {
					t.Fatal(err)
				}
				got = append(got, map[bool]string{true: "end", false: rec.Msg}[rec.End])
			}
			if strings.Join(got, ",") != strings.Join(tt.want, ",") {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
			_ = caller.Close() // as Ctrl-C does: the agent's side must end
			waitDone(t, done)
		})
	}
}

func waitDone(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream's server didn't end")
	}
}

func TestHandler_AgentLogs_AdminOnlyAndEndsWithTheSession(t *testing.T) {
	_, d := newFakeDocker(t)
	var refuse atomic.Bool
	refuse.Store(true)
	a := &asker{refuse: func(Op) bool { return refuse.Load() }}
	ended := make(chan struct{})
	hook := func(ctx context.Context, p wire.AgentLogsParams, emit func(wire.LogRecord) error) error {
		defer close(ended)
		return fakeLogs(ctx, p, emit)
	}
	r := New(d, "box", nil, Options{Owned: true, OwnerOf: func(*tunnel.Peer) string { return alice },
		Authorize: a.authorize, AgentLogs: hook})
	dev, _ := link(t, r)
	params, _ := json.Marshal(wire.AgentLogsParams{Follow: true})
	h := wire.Header{Op: wire.OpAgentLogs, Params: params}
	if _, err := dev.OpenAndWait(t.Context(), h); err == nil || err.Error() != errPolicy.Error() {
		t.Fatalf("err = %v, want the refusal", err)
	}
	if got := a.take(); len(got) != 1 || got[0].Capability != AdminOnly || got[0].Action != wire.OpAgentLogs {
		t.Fatalf("asked %+v", got)
	}
	refuse.Store(false)
	c, err := dev.OpenAndWait(t.Context(), h)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 { // old, end, new
		var rec wire.LogRecord
		if err := wire.ReadJSONLine(c, &rec); err != nil {
			t.Fatal(err)
		}
	}
	_ = dev.Close() // the session drops mid-follow
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the follow outlived its session")
	}
}
