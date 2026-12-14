package node

import (
	"io"
	"net"
	"testing"
	"time"

	"displacer.sh/displacer/internal/tunnel"
)

// tcpPair is both ends of a loopback TCP connection.
func tcpPair(t *testing.T) (client, server net.Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	got := make(chan net.Conn, 1)
	go func() {
		c, _ := ln.Accept()
		got <- c
	}()
	client, err = net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	return client, <-got
}

// A caller hanging up must reach the service as EOF: a keep-alive server
// closes only then, and until it does the stream counts as use and the
// service never sleeps.
func TestTrackedConn_CallerHangsUp_ServiceSeesEOFAndUseEnds(t *testing.T) {
	caller, callerFar := tcpPair(t) // callerFar stands in for the tunnel stream
	svcNear, svc := tcpPair(t)      // svcNear is what DialService returns
	ended := make(chan struct{})
	tracked := &trackedConn{Conn: svcNear, done: func() { close(ended) }}

	// The service: reads until EOF, then closes, as an HTTP server with
	// keep-alive does.
	go func() {
		_, _ = io.Copy(io.Discard, svc)
		_ = svc.Close()
	}()
	piped := make(chan struct{})
	go func() {
		tunnel.Pipe(callerFar, tracked)
		close(piped)
	}()

	_, _ = caller.Write([]byte("GET / HTTP/1.1\r\n\r\n"))
	_ = caller.Close()

	select {
	case <-piped:
	case <-time.After(3 * time.Second):
		t.Fatal("the join never ended: the service didn't hear the caller hang up")
	}
	select {
	case <-ended:
	default:
		t.Error("the stream still counts as use")
	}
}
