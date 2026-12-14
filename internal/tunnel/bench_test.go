package tunnel

import (
	"context"
	"fmt"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"displacer.sh/displacer/internal/wire"
)

// Benchmarks for what one connection through displacer costs on top of the
// network: a session's handshake, opening a dial stream, and copying bytes
// through a stream and through a relay's Pipe.
//
//	go test -run '^$' -bench . -benchmem ./internal/tunnel

func benchID(b *testing.B) *Identity {
	b.Helper()
	id, err := LoadOrCreateIdentity(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	return id
}

// echoService is a TCP server that copies back whatever it reads: the
// "service" a dial stream reaches.
func echoService(b *testing.B) string {
	b.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(c, c); _ = c.Close() }()
		}
	}()
	return ln.Addr().String()
}

// sinkService reads and discards; with n > 0 it writes n bytes and closes
// instead.
func sinkService(b *testing.B, n int64) string {
	b.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				if n > 0 {
					_, _ = io.CopyN(c, zeros{}, n)
					return
				}
				_, _ = io.Copy(io.Discard, c)
			}()
		}
	}()
	return ln.Addr().String()
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// sessionPair connects a client and a server session over conn pairs made
// by dial, the server answering dial streams by connecting to target, the
// way an agent does.
func sessionPair(b *testing.B, dial func() (net.Conn, net.Conn), target string) *Peer {
	b.Helper()
	sid, cid := benchID(b), benchID(b)
	cc, sc := dial()
	srv := make(chan *Peer, 1)
	go func() {
		p, err := Server(sc, ServerConfig{Identity: sid, Name: "agent",
			Authorize: func(wire.Hello, string, bool) (Auth, error) { return Auth{Kind: "controller"}, nil }})
		if err != nil {
			srv <- nil
			return
		}
		srv <- p
		p.Serve(func(_ *Peer, h wire.Header, c net.Conn) {
			up, err := dialNoLinger(target)
			Reply(c, nil, err)
			if err != nil {
				_ = c.Close()
				return
			}
			Pipe(c, up)
		})
	}()
	cp, err := Client(context.Background(), cc, ClientConfig{Identity: cid, Fingerprint: sid.Fingerprint, Node: "laptop"})
	if err != nil {
		b.Fatal(err)
	}
	sp := <-srv
	b.Cleanup(func() { _ = cp.Close(); _ = sp.Close() })
	return cp
}

// dialNoLinger connects with SO_LINGER 0, so a benchmark that opens
// thousands of connections doesn't run out of ports to TIME_WAIT.
func dialNoLinger(addr string) (net.Conn, error) {
	c, err := net.Dial("tcp", addr)
	if err != nil {
		return nil, err
	}
	_ = c.(*net.TCPConn).SetLinger(0)
	return c, nil
}

// tcpPair is two ends of a loopback TCP connection.
func tcpPair(b *testing.B) (net.Conn, net.Conn) {
	b.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	ch := make(chan net.Conn, 1)
	go func() { c, _ := ln.Accept(); ch <- c }()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		b.Fatal(err)
	}
	return c, <-ch
}

// BenchmarkHandshake is one session: TCP connect, TLS 1.3 with client
// certificates, the Hello exchange and yamux. A link pays it once, not per
// connection.
func BenchmarkHandshake(b *testing.B) {
	sid, cid := benchID(b), benchID(b)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	cfg := ServerConfig{Identity: sid, Name: "agent", Token: "tok",
		Authorize: func(wire.Hello, string, bool) (Auth, error) { return Auth{}, nil }}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				if p, err := Server(c, cfg); err == nil {
					<-p.Done()
				}
			}()
		}
	}()
	cc := ClientConfig{Identity: cid, Fingerprint: sid.Fingerprint, Token: "tok", Node: "laptop"}
	b.ResetTimer()
	for b.Loop() {
		c, err := dialNoLinger(ln.Addr().String())
		if err != nil {
			b.Fatal(err)
		}
		p, err := Client(context.Background(), c, cc)
		if err != nil {
			b.Fatal(err)
		}
		_ = p.Close()
	}
}

// BenchmarkDialRoundTrip is what a new proxied connection costs on a link
// that is already up: open a stream, send the dial header, wait for the
// agent to connect to the service and answer, then one 64-byte echo. The
// baseline is the same echo over a fresh direct TCP connection.
func BenchmarkDialRoundTrip(b *testing.B) {
	target := echoService(b)
	msg := make([]byte, 64)
	buf := make([]byte, 64)
	b.Run("direct-tcp", func(b *testing.B) {
		for b.Loop() {
			c, err := dialNoLinger(target)
			if err != nil {
				b.Fatal(err)
			}
			_, _ = c.Write(msg)
			if _, err := io.ReadFull(c, buf); err != nil {
				b.Fatal(err)
			}
			_ = c.Close()
		}
	})
	b.Run("tunnel", func(b *testing.B) {
		p := sessionPair(b, func() (net.Conn, net.Conn) { return tcpPair(b) }, target)
		for b.Loop() {
			c, err := p.Dial(context.Background(), "", "p", "svc", 1)
			if err != nil {
				b.Fatal(err)
			}
			_, _ = c.Write(msg)
			if _, err := io.ReadFull(c, buf); err != nil {
				b.Fatal(err)
			}
			_ = c.Close()
		}
	})
}

// BenchmarkRequestRoundTrip is one small request and reply on a connection
// that is already open: what a keep-alive HTTP request or a database query
// adds per round trip.
func BenchmarkRequestRoundTrip(b *testing.B) {
	target := echoService(b)
	run := func(b *testing.B, c net.Conn) {
		msg, buf := make([]byte, 64), make([]byte, 64)
		for b.Loop() {
			_, _ = c.Write(msg)
			if _, err := io.ReadFull(c, buf); err != nil {
				b.Fatal(err)
			}
		}
	}
	b.Run("direct-tcp", func(b *testing.B) {
		c, err := net.Dial("tcp", target)
		if err != nil {
			b.Fatal(err)
		}
		defer func() { _ = c.Close() }()
		run(b, c)
	})
	b.Run("tunnel", func(b *testing.B) {
		p := sessionPair(b, func() (net.Conn, net.Conn) { return tcpPair(b) }, target)
		c, err := p.Dial(context.Background(), "", "p", "svc", 1)
		if err != nil {
			b.Fatal(err)
		}
		defer func() { _ = c.Close() }()
		run(b, c)
	})
	b.Run("tunnel+relay", func(b *testing.B) {
		// A relay joins two streams with Pipe: the bytes cross one more
		// copy and one more loopback hop, still inside one TLS session.
		p := sessionPair(b, func() (net.Conn, net.Conn) { return relayedPair(b) }, target)
		c, err := p.Dial(context.Background(), "", "p", "svc", 1)
		if err != nil {
			b.Fatal(err)
		}
		defer func() { _ = c.Close() }()
		run(b, c)
	})
}

// relayedPair is two conns joined through a relay's Pipe in the middle, the
// way a hub joins a laptop's stream to an agent's.
func relayedPair(b *testing.B) (net.Conn, net.Conn) {
	a1, a2 := tcpPair(b)
	b1, b2 := tcpPair(b)
	go Pipe(a2, b1)
	return a1, b2
}

// BenchmarkThroughput is a bulk transfer through one stream, both ways, on
// loopback: the CPU cost of TLS, yamux framing and the copies.
func BenchmarkThroughput(b *testing.B) {
	const chunk = 1 << 20
	for _, dir := range []string{"upload", "download"} {
		b.Run(dir, func(b *testing.B) {
			var target string
			if dir == "upload" {
				target = sinkService(b, 0)
			} else {
				target = sinkService(b, 1<<62)
			}
			p := sessionPair(b, func() (net.Conn, net.Conn) { return tcpPair(b) }, target)
			c, err := p.Dial(context.Background(), "", "p", "svc", 1)
			if err != nil {
				b.Fatal(err)
			}
			defer func() { _ = c.Close() }()
			buf := make([]byte, chunk)
			b.SetBytes(chunk)
			for b.Loop() {
				if dir == "upload" {
					_, err = c.Write(buf)
				} else {
					_, err = io.ReadFull(c, buf)
				}
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkThroughputRTT is a download through one stream over a link with
// a round-trip time, and no bandwidth limit. A stream's throughput is then
// bounded by its flow-control window divided by the RTT: yamux's default
// 256 KiB window caps one stream at ~2.6 MB/s on a 100 ms link however fast
// the network is.
func BenchmarkThroughputRTT(b *testing.B) {
	const chunk = 1 << 20
	for _, rtt := range []time.Duration{10 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond} {
		b.Run(fmt.Sprintf("rtt=%s", rtt), func(b *testing.B) {
			target := sinkService(b, 1<<62)
			p := sessionPair(b, func() (net.Conn, net.Conn) { return delayedPair(b, rtt/2) }, target)
			c, err := p.Dial(context.Background(), "", "p", "svc", 1)
			if err != nil {
				b.Fatal(err)
			}
			defer func() { _ = c.Close() }()
			buf := make([]byte, chunk)
			if _, err := io.ReadFull(c, buf); err != nil { // past slow start of the window
				b.Fatal(err)
			}
			b.SetBytes(chunk)
			for b.Loop() {
				if _, err := io.ReadFull(c, buf); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// delayedPair is a loopback connection whose bytes each way arrive oneWay
// later than they were written, with no limit on bandwidth: a long, fat
// network.
func delayedPair(b *testing.B, oneWay time.Duration) (net.Conn, net.Conn) {
	a1, a2 := tcpPair(b)
	b1, b2 := tcpPair(b)
	go delay(a2, b1, oneWay)
	go delay(b1, a2, oneWay)
	return a1, b2
}

// delay copies src to dst, holding each chunk until oneWay after it was
// read. The reader never waits on the writer, so the delay adds no
// backpressure of its own.
func delay(src, dst net.Conn, oneWay time.Duration) {
	type chunk struct {
		at time.Time
		b  []byte
	}
	var (
		mu    sync.Mutex
		queue []chunk
		ready = make(chan struct{}, 1)
		done  = make(chan struct{})
	)
	go func() {
		defer close(done)
		for {
			mu.Lock()
			if len(queue) == 0 {
				mu.Unlock()
				if _, ok := <-ready; !ok {
					return
				}
				continue
			}
			c := queue[0]
			queue = queue[1:]
			mu.Unlock()
			time.Sleep(time.Until(c.at.Add(oneWay)))
			if _, err := dst.Write(c.b); err != nil {
				return
			}
		}
	}()
	buf := make([]byte, 64<<10)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			mu.Lock()
			queue = append(queue, chunk{at: time.Now(), b: append([]byte(nil), buf[:n]...)})
			mu.Unlock()
			select {
			case ready <- struct{}{}:
			default:
			}
		}
		if err != nil {
			close(ready)
			<-done
			_ = dst.Close()
			return
		}
	}
}
