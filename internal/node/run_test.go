package node

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/wire"
)

// attachEngine is a wakeEngine that runs commands: each prints to both
// streams and exits with code.
type attachEngine struct {
	*wakeEngine
	code int
	got  engine.Attach
}

func (e *attachEngine) Attach(_ context.Context, _ string, a engine.Attach, stdout, stderr io.Writer) (int, error) {
	e.got = a
	_, _ = io.WriteString(stdout, "ran "+strings.Join(a.Cmd, " ")+"\n")
	_, _ = io.WriteString(stderr, "a warning\n")
	return e.code, nil
}

func TestServeRun_Engines_StreamsOutputThenHowItEnded(t *testing.T) {
	t.Parallel()
	running := engine.Workload{State: engine.StateRunning, Labels: map[string]string{LabelService: "api"}}
	tests := []struct {
		name      string
		attaches  bool
		container bool
		want      []wire.RunOutput
	}{
		{"runs and passes on the exit status", true, true, []wire.RunOutput{
			{Stdout: []byte("ran go test ./...\n")}, {Stderr: []byte("a warning\n")}, {Done: true, Exit: 3}}},
		{"an engine that can't stream", false, true, []wire.RunOutput{
			{Done: true, Error: "run: node box's engine can't stream a command's output"}}},
		{"no container", true, false, []wire.RunOutput{
			{Done: true, Error: "api is not running on node box"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			we := &wakeEngine{cs: map[string]*scripted{}}
			var e engine.Engine = we
			ae := &attachEngine{wakeEngine: we, code: 3}
			if tt.attaches {
				e = ae
			}
			r := New(e, "box", nil, Options{ReadyTimeout: time.Second})
			if tt.container {
				we.cs[r.containerName("demo", "api", "service")] = &scripted{looks: []engine.Workload{running}}
			}
			params, _ := json.Marshal(wire.RunParams{Project: "demo", Service: "api", Cmd: []string{"go", "test", "./..."}, Dir: "/src"})
			srv, cli := net.Pipe()
			go r.serveRun(context.Background(), "", wire.Header{Op: wire.OpRun, Params: params}, srv)

			got := readRunLines(t, cli)
			if len(got) != len(tt.want) {
				t.Fatalf("got %d lines %+v, want %+v", len(got), got, tt.want)
			}
			for i := range got {
				g, w := got[i], tt.want[i]
				if string(g.Stdout) != string(w.Stdout) || string(g.Stderr) != string(w.Stderr) || g.Done != w.Done || g.Exit != w.Exit || g.Error != w.Error {
					t.Errorf("line %d = %+v, want %+v", i, g, w)
				}
			}
			if tt.attaches && tt.container && ae.got.Dir != "/src" {
				t.Errorf("ran in %q, want /src", ae.got.Dir)
			}
		})
	}
}

// readRunLines reads OpRun's stream from c: the Response line, then every
// RunOutput line up to the one marked Done.
func readRunLines(t *testing.T, c net.Conn) []wire.RunOutput {
	t.Helper()
	defer func() { _ = c.Close() }()
	sc := bufio.NewScanner(c)
	if !sc.Scan() {
		t.Fatal("no response line")
	}
	var resp wire.Response
	if err := json.Unmarshal(sc.Bytes(), &resp); err != nil || resp.Error != "" {
		t.Fatalf("response %s: %v", sc.Bytes(), err)
	}
	var out []wire.RunOutput
	for sc.Scan() {
		var o wire.RunOutput
		if err := json.Unmarshal(sc.Bytes(), &o); err != nil {
			t.Fatal(err)
		}
		out = append(out, o)
		if o.Done {
			break
		}
	}
	return out
}
