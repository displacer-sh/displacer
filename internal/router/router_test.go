package router

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// backend is an HTTP server that answers with its name, counts the
// connections it accepted, and echoes upgraded (WebSocket-style) streams.
func backend(t *testing.T, name string, conns *atomic.Int32) string {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Upgrade") == "echo" {
			conn, rw, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: echo\r\n\r\n")
			_ = rw.Flush()
			_, _ = io.Copy(conn, rw)
			return
		}
		fmt.Fprintf(w, "%s host=%s path=%s", name, r.Host, r.URL.Path)
	}))
	srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew && conns != nil {
			conns.Add(1)
		}
	}
	srv.Start()
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().String()
}

func route(host, inst, svc, addr string) Route {
	return Route{Host: host, Instance: inst, Service: svc, Port: 8080, Dial: func(ctx context.Context) (net.Conn, error) {
		if addr == "" {
			return nil, errors.New("connection refused")
		}
		var d net.Dialer
		return d.DialContext(ctx, "tcp", addr)
	}}
}

func TestLookup_HostHeaders_MatchRoute(t *testing.T) {
	routes := []Route{
		{Host: "api.demo.localhost", Instance: "demo", Service: "api"},
		{Host: "api.feat-login.demo.localhost", Instance: "demo.feat-login", Service: "api"},
		{Host: "web.feat-login.demo.localhost", Instance: "demo.feat-login", Service: "web"},
	}
	tests := []struct {
		host     string
		instance string // "" means no route
		service  string
	}{
		{"api.demo.localhost", "demo", "api"},
		{"api.demo.localhost:7480", "demo", "api"},
		{"API.Demo.LOCALHOST:7480", "demo", "api"},
		{"api.demo.localhost.", "demo", "api"},
		{"api.feat-login.demo.localhost:7480", "demo.feat-login", "api"},
		{"web.feat-login.demo.localhost", "demo.feat-login", "web"},
		{"web.demo.localhost", "", ""},
		{"api.other.demo.localhost", "", ""},
		{"demo.localhost", "", ""},
		{"localhost:7480", "", ""},
		{"127.0.0.1:7480", "", ""},
		{"", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.host, func(t *testing.T) {
			rt, ok := Lookup(routes, tt.host)
			if ok != (tt.instance != "") || rt.Instance != tt.instance || rt.Service != tt.service {
				t.Errorf("Lookup(%q) = %s/%s %v, want %s/%s", tt.host, rt.Instance, rt.Service, ok, tt.instance, tt.service)
			}
		})
	}
}

func TestRouter_Requests_ReachTheirInstance(t *testing.T) {
	base, overlay := backend(t, "base-api", nil), backend(t, "overlay-api", nil)
	routes := []Route{
		route("api.demo.localhost", "demo", "api", base),
		route("api.feat.demo.localhost", "demo.feat", "api", overlay),
		route("down.demo.localhost", "demo", "down", ""),
	}
	srv := httptest.NewServer(New(func() []Route { return routes }, nil))
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port

	tests := []struct {
		host     string
		status   int
		contains string
	}{
		{"api.demo.localhost", 200, "base-api host=api.demo.localhost"},
		{fmt.Sprintf("api.demo.localhost:%d", port), 200, "base-api"},
		{"api.feat.demo.localhost", 200, "overlay-api host=api.feat.demo.localhost path=/x/y"},
		{"nope.demo.localhost", 404, "http://api.feat.demo.localhost/"},
		{fmt.Sprintf("nope.localhost:%d", port), 404, fmt.Sprintf("http://api.demo.localhost:%d/", port)},
		{"down.demo.localhost", 502, "down of demo isn't answering"},
	}
	for _, tt := range tests {
		t.Run(tt.host, func(t *testing.T) {
			req, _ := http.NewRequest("GET", srv.URL+"/x/y", nil)
			req.Host = tt.host
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(res.Body)
			_ = res.Body.Close()
			if res.StatusCode != tt.status || !strings.Contains(string(body), tt.contains) {
				t.Errorf("%s: %d %q, want %d containing %q", tt.host, res.StatusCode, body, tt.status, tt.contains)
			}
		})
	}
}

func TestRouter_KeepAlive_ReusesUpstreamConnection(t *testing.T) {
	var conns atomic.Int32
	addr := backend(t, "api", &conns)
	routes := []Route{route("api.demo.localhost", "demo", "api", addr)}
	srv := httptest.NewServer(New(func() []Route { return routes }, nil))
	defer srv.Close()
	for range 5 {
		req, _ := http.NewRequest("GET", srv.URL, nil)
		req.Host = "api.demo.localhost"
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
	}
	if n := conns.Load(); n != 1 {
		t.Errorf("upstream connections = %d, want 1", n)
	}
}

func TestRouter_Upgrade_PassesStreamThrough(t *testing.T) {
	addr := backend(t, "ws", nil)
	routes := []Route{route("ws.demo.localhost", "demo", "ws", addr)}
	srv := httptest.NewServer(New(func() []Route { return routes }, nil))
	defer srv.Close()
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprint(conn, "GET /socket HTTP/1.1\r\nHost: ws.demo.localhost\r\nConnection: Upgrade\r\nUpgrade: echo\r\n\r\n")
	br := bufio.NewReader(conn)
	res, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status = %d, want 101", res.StatusCode)
	}
	fmt.Fprint(conn, "ping\n")
	line, err := br.ReadString('\n')
	if err != nil || line != "ping\n" {
		t.Errorf("echo = %q, %v", line, err)
	}
}
