package daemon

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"displacer.sh/displacer/internal/config"
	"displacer.sh/displacer/internal/controller"
)

func testDaemon(t *testing.T) *Daemon {
	t.Helper()
	return &Daemon{cfg: config.Config{Dir: t.TempDir()}, log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		projects: map[string]*project{}, subs: map[chan controller.Event]string{}, suppressed: map[string]bool{}, unloadable: map[string]registration{}}
}

// A project waiting for its server, then taken down, says so on the
// socket's event stream: each a lifecycle event, with its state.
func TestHandleEvents_WaitThenDown_StreamsLifecycleStates(t *testing.T) {
	d := testDaemon(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "compose.yaml")
	if err := os.WriteFile(file, []byte("name: demo\nservices:\n  api:\n    image: nginx\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(http.HandlerFunc(d.handleEvents))
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", ts.URL, nil)
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	for {
		d.mu.Lock()
		n := len(d.subs)
		d.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	d.wait(registration{File: file}, errors.New("box doesn't answer"))
	if st := d.stateOf("demo"); st != controller.StateWaiting {
		t.Fatalf("demo is %q, want waiting", st)
	}
	if err := d.Down(ctx, "demo"); err != nil {
		t.Fatal(err)
	}

	sc := bufio.NewScanner(resp.Body)
	var states []string
	for len(states) < 2 && sc.Scan() {
		var e controller.Event
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		if e.Project != "demo" {
			t.Errorf("event for %q: %+v", e.Project, e)
		}
		states = append(states, e.State)
	}
	if len(states) != 2 || states[0] != controller.StateWaiting || states[1] != controller.StateDown {
		t.Errorf("states %v, want [waiting down]", states)
	}
	if st := d.stateOf("demo"); st != "" {
		t.Errorf("after down, demo is %q", st)
	}
}

func (d *Daemon) stateOf(id string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if p := d.projects[id]; p != nil {
		return p.state
	}
	return ""
}

// Events reach the event log with the node's name, and a daemon started
// again on the same config directory has them back as its backlog.
func TestOpenEvents_Restart_RestoresBacklog(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Config{Dir: dir, Events: config.Events{MaxAge: time.Hour, MaxSize: 1 << 20}}
	first := testDaemon(t)
	first.cfg, first.nodeName = cfg, "laptop"
	first.openEvents()
	first.publish(controller.Event{Time: time.Now(), Project: "demo", Message: "moved db to devbox"})
	first.note("daemon stopping")
	first.closeEvents()

	data, err := os.ReadFile(filepath.Join(cfg.EventsDir(), "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var line struct {
		Node    string `json:"node"`
		Project string `json:"project"`
		Message string `json:"message"`
	}
	first1, _, _ := bytes.Cut(data, []byte{'\n'})
	if err := json.Unmarshal(first1, &line); err != nil {
		t.Fatal(err)
	}
	if line.Node != "laptop" || line.Project != "demo" || line.Message != "moved db to devbox" {
		t.Errorf("first line on disk = %+v", line)
	}

	second := testDaemon(t)
	second.cfg, second.nodeName = cfg, "laptop"
	second.openEvents()
	defer second.closeEvents()
	got := second.RecentEvents("")
	if len(got) != 2 || got[0].Message != "moved db to devbox" || got[1].Message != "daemon stopping" {
		t.Errorf("backlog after restart = %+v", got)
	}
	if demo := second.RecentEvents("demo"); len(demo) != 1 {
		t.Errorf("demo's backlog = %+v", demo)
	}
}
