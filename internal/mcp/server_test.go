package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"displacer.sh/displacer/internal/daemon"
)

// connect serves newServer for cl in memory and returns a connected client.
func connect(t *testing.T, cl *daemon.Client) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	st, ct := mcp.NewInMemoryTransports()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = newServer(cl, "/nonexistent", "test", nil).Run(ctx, st)
	}()
	c := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil)
	cs, err := c.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close(); <-done })
	return cs
}

// shortSocket is a unix socket path short enough for macOS's limit.
func shortSocket(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "sw")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "d.sock")
}

func TestServe_ListTools_AllToolsWithSchemas(t *testing.T) {
	cs := connect(t, daemon.NewClient(shortSocket(t)))
	if got := cs.InitializeResult().ServerInfo.Name; got != "displacer" {
		t.Errorf("server name = %q", got)
	}
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"displacer_status":   nil,
		"displacer_shift":    {"service", "placement"},
		"displacer_redeploy": {"service"},
		"displacer_fork":     {"service"},
		"displacer_unfork":   {"service"},
		"displacer_sync":     nil,
		"displacer_logs":     {"service"},
		"displacer_run":      {"service", "command"},
		"displacer_offline":  nil,
		"displacer_online":   nil,
		"displacer_need":     {"service", "intent"},
		"displacer_done":     {"service"},
		"displacer_advice":   nil,
		"displacer_apply":    {"ids"},
	}
	if len(res.Tools) != len(want) {
		t.Errorf("got %d tools, want %d", len(res.Tools), len(want))
	}
	for _, tl := range res.Tools {
		req, ok := want[tl.Name]
		if !ok {
			t.Errorf("unexpected tool %q", tl.Name)
			continue
		}
		s, _ := tl.InputSchema.(map[string]any)
		if s["type"] != "object" {
			t.Errorf("%s: schema type = %v", tl.Name, s["type"])
		}
		var got []string
		for _, r := range asSlice(s["required"]) {
			got = append(got, r.(string))
		}
		if strings.Join(got, ",") != strings.Join(req, ",") {
			t.Errorf("%s: required = %v, want %v", tl.Name, got, req)
		}
		if props, _ := s["properties"].(map[string]any); props["directory"] == nil {
			t.Errorf("%s: no directory argument", tl.Name)
		}
		if tl.Annotations == nil {
			t.Errorf("%s: no annotations", tl.Name)
		}
	}
}

func asSlice(v any) []any { s, _ := v.([]any); return s }

func TestServe_CallWithoutDaemon_ReturnsToolError(t *testing.T) {
	cs := connect(t, daemon.NewClient(shortSocket(t)))
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "displacer_status"})
	if err != nil {
		t.Fatalf("protocol error: %v", err)
	}
	if !res.IsError {
		t.Fatal("want isError")
	}
	if text := res.Content[0].(*mcp.TextContent).Text; !strings.Contains(text, "not running") {
		t.Errorf("text = %q", text)
	}
}

func TestServe_SlowCall_DoesNotBlockPing(t *testing.T) {
	sock := shortSocket(t)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	srv := &http.Server{Handler: http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}), ReadHeaderTimeout: time.Second}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { close(release); _ = srv.Close() })

	// Speak raw JSON-RPC over the stdio entry point, as a 2025-06-18 client
	// (ping was removed in later protocol versions).
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, daemon.NewClient(sock), inR, outW, "/nonexistent", "test") }()
	t.Cleanup(func() { cancel(); _ = inW.Close(); _ = outR.Close(); <-done })

	ids := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(outR)
		for sc.Scan() {
			var m struct {
				ID json.RawMessage `json:"id"`
			}
			_ = json.Unmarshal(sc.Bytes(), &m)
			ids <- string(m.ID)
		}
		close(ids)
	}()
	for _, line := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"displacer_status","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"ping"}`,
	} {
		if _, err := inW.Write([]byte(line + "\n")); err != nil {
			t.Fatal(err)
		}
	}
	timeout := time.After(2 * time.Second)
	for {
		select {
		case id, ok := <-ids:
			if !ok {
				t.Fatal("server closed output")
			}
			switch id {
			case "2":
				t.Fatal("tool call answered before ping; the fake daemon should hold it")
			case "3":
				return
			}
		case <-timeout:
			t.Fatal("no ping response while a tool call is in flight")
		}
	}
}

func TestNewServer_ClientInitializes_ReportsItsInfo(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan *mcp.Implementation, 1)
	st, ct := mcp.NewInMemoryTransports()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = newServer(nil, "/nonexistent", "test", func(ci *mcp.Implementation) { got <- ci }).Run(ctx, st)
	}()
	c := mcp.NewClient(&mcp.Implementation{Name: "claude-code", Version: "2.1.0"}, nil)
	cs, err := c.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cs.Close(); <-done }()
	select {
	case ci := <-got:
		if ci.Name != "claude-code" || ci.Version != "2.1.0" {
			t.Errorf("client info = %+v", ci)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("initialized was never reported")
	}
}
