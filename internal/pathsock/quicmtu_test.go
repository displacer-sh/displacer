package pathsock

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"io"
	"math/big"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/quic-go/quic-go"
)

// testCert is a self-signed certificate for a QUIC server in tests.
func testCert(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// quicOver runs a QUIC connection over two Conns, with path MTU discovery,
// and returns the client end and the server end's stream of received data.
func quicOver(t *testing.T, ca, cb *Conn) (*quic.Conn, *quic.Conn) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	qcfg := &quic.Config{CongestionControl: quic.CongestionControlBBR, MaxIdleTimeout: 30 * time.Second}
	srvTr := &quic.Transport{Conn: cb}
	t.Cleanup(func() { _ = srvTr.Close() })
	ln, err := srvTr.Listen(&tls.Config{Certificates: []tls.Certificate{testCert(t)}, NextProtos: []string{"t"}}, qcfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	cliTr := &quic.Transport{Conn: ca}
	t.Cleanup(func() { _ = cliTr.Close() })
	accepted := make(chan *quic.Conn, 1)
	go func() {
		qc, err := ln.Accept(ctx)
		if err == nil {
			accepted <- qc
		}
	}()
	//nolint:gosec // a test client of a test server
	qa, err := cliTr.Dial(ctx, PeerAddr, &tls.Config{InsecureSkipVerify: true, NextProtos: []string{"t"}}, qcfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = qa.CloseWithError(0, "") })
	select {
	case qb := <-accepted:
		t.Cleanup(func() { _ = qb.CloseWithError(0, "") })
		return qa, qb
	case <-ctx.Done():
		t.Fatal("no QUIC connection")
	}
	return nil, nil
}

// send moves n bytes from a to b on a new stream and reports whether all of
// them arrived within d.
func send(t *testing.T, a, b *quic.Conn, n int, d time.Duration) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	done := make(chan int64, 1)
	go func() {
		st, err := b.AcceptStream(ctx)
		if err != nil {
			done <- -1
			return
		}
		got, _ := io.Copy(io.Discard, st)
		done <- got
	}()
	st, err := a.OpenStreamSync(ctx)
	if err != nil {
		return false
	}
	go func() {
		_ = st.SetWriteDeadline(time.Now().Add(d))
		_, _ = st.Write(make([]byte, n))
		_ = st.Close()
	}()
	select {
	case got := <-done:
		return got == int64(n)
	case <-ctx.Done():
		return false
	}
}

// A link learns large packets on one direct path, then moves to a path
// that carries less. With QUIC told to look again on every path change it
// keeps going; without, every full-size packet is lost and the stream
// stalls while small keepalives still pass.
func TestConn_QUICPathMTU_SmallerPathAfterMove_StreamSurvives(t *testing.T) {
	tests := []struct {
		name  string
		reset bool
		want  bool
	}{
		{"reset on path change", true, true},
		{"no reset", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			a := w.host("192.0.2.10", "", perSocket)
			b := w.host("192.0.2.20", "", perSocket)
			var qs [2]atomic.Pointer[quic.Conn]
			ca, cb := pairWith(t, a, b, func(i int, c *Config) {
				c.OnPath = func(Path) {
					if q := qs[i].Load(); q != nil && tt.reset {
						q.ResetPathMTU()
					}
				}
			})
			if !ca.DontFragment() || !cb.DontFragment() {
				t.Skip("don't-fragment isn't supported here")
			}
			waitDirect(t, ca, true, 5*time.Second)
			waitDirect(t, cb, true, 5*time.Second)
			qa, qb := quicOver(t, ca, cb)
			qs[0].Store(qa)
			qs[1].Store(qb)

			deadline := time.Now().Add(10 * time.Second)
			for w.largestSent() <= 1300 && time.Now().Before(deadline) {
				if !send(t, qa, qb, 1<<20, 5*time.Second) {
					t.Fatal("transfer failed before the move")
				}
			}
			if got := w.largestSent(); got <= 1300 {
				t.Fatalf("QUIC never grew its packets: largest datagram %d", got)
			}

			// Move the link: the direct path goes, and comes back carrying
			// at most 1,300 bytes.
			w.setDrop(func(src, dst netip.AddrPort) bool { return true })
			waitDirect(t, ca, false, 6*time.Second)
			w.setMTU(1300)
			w.setDrop(nil)
			waitDirect(t, ca, true, 20*time.Second)
			waitDirect(t, cb, true, 20*time.Second)

			if got := send(t, qa, qb, 1<<20, 5*time.Second); got != tt.want {
				t.Fatalf("transfer after the move: ok=%v, want %v", got, tt.want)
			}
		})
	}
}
