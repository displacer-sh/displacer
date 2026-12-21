package tunnel

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/yamux"

	"displacer.sh/displacer/internal/wire"
)

// ClientConfig is the dialing side of a handshake.
type ClientConfig struct {
	// Identity is this node's certificate.
	Identity *Identity
	// Fingerprint is the server's pinned certificate fingerprint.
	Fingerprint string
	// Token is the server's pairing or hub token, if this node has one. It
	// is never sent: the client proves it knows it, and the server must
	// prove it knows it too.
	Token string
	// ProofOptional accepts a server that doesn't prove it holds Token, as
	// long as it presents the pinned certificate. A hub whose fingerprint
	// was pinned before (`hub join`, or given in a new server's user-data)
	// is already authenticated by it, and it no longer proves a token it
	// rotated, or a node's one-time token it has spent. A wrong proof is
	// still refused.
	ProofOptional bool
	// Node is this node's name.
	Node string
	// Cred, if set, is called for each handshake and its result sent as
	// Hello.Cred: a fresh team certificate.
	Cred func() json.RawMessage
	// Version, if set, is sent in place of this build's (tests).
	Version *wire.Version
	// QUICIdle, if set, is how long a QUIC session may hear nothing before
	// it ends (ClientQUIC only).
	QUICIdle time.Duration
	// ServerName is the name this node dialed the server by, sent in the
	// TLS handshake (SNI) so the server learns a name it's reached at
	// (Peer.ReachedAs). DialTCP fills it in from a named address. It
	// isn't checked: the server is checked by Fingerprint.
	ServerName string
	// PathMTU lets QUIC grow its packets past 1,280 bytes to what the path
	// carries (ClientQUIC only). The packet connection must set the don't-fragment
	// bit, and the caller must call Peer.ResetPathMTU when its path changes.
	PathMTU bool
}

// ours is the version a node sends: v, or this build's.
func ours(v *wire.Version) wire.Version {
	if v != nil {
		return *v
	}
	return wire.This()
}

// Auth says why a server accepted a client.
type Auth struct {
	// Kind is set by the server's Authorize: "controller", "peer",
	// "member" and so on.
	Kind string
	// STUN is a hub's UDP port for its STUN responder, as the client
	// learns it from the HelloReply.
	STUN string
	// Owner is set for a controller an agent accepts: OwnerID of its
	// certificate. The agent keeps each owner's projects apart.
	Owner string
}

// ServerConfig is the accepting side of a handshake.
type ServerConfig struct {
	// Identity is this node's certificate.
	Identity *Identity
	// Name is this node's name.
	Name string
	// Token is what a client may prove it knows; "" for none.
	Token string
	// Authorize decides whether a client may connect, from its Hello, its
	// certificate's fingerprint and whether it showed it knows Token. Its
	// Auth is attached to the Peer.
	Authorize func(h wire.Hello, fingerprint string, tokenOK bool) (Auth, error)
	// NodeTokens, if set, gives the tokens the node named node may prove
	// (a hub's one-time tokens: one for a new server, open ones for a
	// teammate's laptop). A client that proves one, and not Token, is
	// decided by AuthorizeNode, which is told which one.
	NodeTokens    func(node string) []string
	AuthorizeNode func(h wire.Hello, fingerprint, token string) (Auth, error)
	// Version, if set, is sent in place of this build's (tests).
	Version *wire.Version
	// QUICIdle, if set, is how long a QUIC session may hear nothing before
	// it ends (ServerQUIC only).
	QUICIdle time.Duration
	// PathMTU lets QUIC grow its packets past 1,280 bytes to what the path
	// carries (ServerQUIC only). The packet connection must set the don't-fragment
	// bit, and the caller must call Peer.ResetPathMTU when its path changes.
	PathMTU bool
}

// clientCurves leaves out the post-quantum X25519MLKEM768 key share. With it
// the ClientHello spans two TCP segments, and some home routers and Wi-Fi
// access points that inspect TLS stall on that (seen on a real LAN: the
// handshake never completes). Revisit once such boxes are rare.
var clientCurves = []tls.CurveID{tls.X25519, tls.CurveP256}

// handshakeTimeout bounds a handshake, and the wait for a stream's Header,
// when the context sets no deadline.
const handshakeTimeout = 15 * time.Second

// clientTLS verifies the server by its pinned fingerprint and presents
// this node's certificate. The usual chain verification is off and
// VerifyPeerCertificate does the check instead. No ClientSessionCache is
// set, and none may be: VerifyPeerCertificate doesn't run on a resumed
// session, so resumption would skip the pin.
func clientTLS(cfg ClientConfig) *tls.Config {
	return &tls.Config{
		InsecureSkipVerify: true, // verified by fingerprint below
		MinVersion:         tls.VersionTLS13,
		CurvePreferences:   clientCurves,
		Certificates:       []tls.Certificate{cfg.Identity.Cert},
		ServerName:         cfg.ServerName,
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) == 0 || Fingerprint(raw[0]) != cfg.Fingerprint {
				return fmt.Errorf("peer certificate changed (expected %s…); re-pair if this is expected", short(cfg.Fingerprint))
			}
			return nil
		},
	}
}

// serverTLS asks for any client certificate: serverHello's Authorize
// decides what it may do.
func serverTLS(cfg ServerConfig) *tls.Config {
	return &tls.Config{
		Certificates: []tls.Certificate{cfg.Identity.Cert},
		MinVersion:   tls.VersionTLS13,
		ClientAuth:   tls.RequireAnyClientCert, // checked by Authorize
	}
}

// Client runs the dialing side of a handshake over conn. It closes conn on
// failure.
func Client(ctx context.Context, conn net.Conn, cfg ClientConfig) (*Peer, error) {
	tc := tls.Client(conn, clientTLS(cfg))
	fail := func(err error) (*Peer, error) { _ = tc.Close(); return nil, err }
	_ = tc.SetDeadline(deadline(ctx))
	if err := tc.HandshakeContext(ctx); err != nil {
		return fail(err)
	}
	reply, err := clientHello(tc, cfg)
	if err != nil {
		return fail(err)
	}
	_ = tc.SetDeadline(time.Time{})
	sess, err := yamux.Client(tc, yamuxConfig())
	if err != nil {
		return fail(err)
	}
	return &Peer{Name: reply.Node, Fingerprint: cfg.Fingerprint, Auth: Auth{STUN: reply.STUN}, Version: reply.Version, sess: yamuxSession{sess}}, nil
}

// clientHello sends this node's Hello on an authenticated connection and
// checks the server's reply: its proof, and that the two share a protocol
// level (a server from before versions doesn't check, so this side does).
func clientHello(rw io.ReadWriter, cfg ClientConfig) (wire.HelloReply, error) {
	hello := wire.Hello{Version: ours(cfg.Version), Node: cfg.Node}
	if cfg.Cred != nil {
		hello.Cred = cfg.Cred()
	}
	if cfg.Token != "" {
		hello.Proof = proof(cfg.Token, "client", cfg.Identity.Fingerprint, cfg.Fingerprint)
	}
	var reply wire.HelloReply
	if err := wire.WriteJSONLine(rw, hello); err != nil {
		return reply, err
	}
	if err := wire.ReadJSONLine(rw, &reply); err != nil {
		return reply, err
	}
	if reply.Error != "" {
		return reply, errors.New(reply.Error)
	}
	if cfg.Token != "" && (!cfg.ProofOptional || reply.Proof != "") &&
		!equalProof(reply.Proof, proof(cfg.Token, "server", cfg.Identity.Fingerprint, cfg.Fingerprint)) {
		return reply, fmt.Errorf("node %q (certificate %s…) didn't prove it holds the token: not the node the token is for, or an older build of displacer", reply.Node, short(cfg.Fingerprint))
	}
	if err := wire.CheckWindow(cfg.Node, hello.Version, reply.Node, reply.Version); err != nil {
		return reply, err
	}
	return reply, nil
}

// Server runs the accepting side of a handshake over conn. It closes conn on
// failure.
func Server(conn net.Conn, cfg ServerConfig) (*Peer, error) {
	tc := tls.Server(conn, serverTLS(cfg))
	fail := func(err error) (*Peer, error) { _ = tc.Close(); return nil, err }
	_ = tc.SetDeadline(time.Now().Add(handshakeTimeout))
	if err := tc.Handshake(); err != nil {
		return fail(err)
	}
	certs := tc.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return fail(errors.New("no client certificate"))
	}
	hello, auth, err := serverHello(tc, cfg, Fingerprint(certs[0].Raw))
	if err != nil {
		return fail(err)
	}
	_ = tc.SetDeadline(time.Time{})
	sess, err := yamux.Server(tc, yamuxConfig())
	if err != nil {
		return fail(err)
	}
	return &Peer{Name: hello.Node, Fingerprint: Fingerprint(certs[0].Raw), Auth: auth, Version: hello.Version,
		ReachedAs: reachedAs(tc.ConnectionState().ServerName), sess: yamuxSession{sess}}, nil
}

// serverHello reads a client's Hello on an authenticated connection from
// the certificate fp, decides whether to accept it, and answers. A client
// outside this build's protocol window is refused with a reason that
// names the node to update.
func serverHello(rw io.ReadWriter, cfg ServerConfig, fp string) (wire.Hello, Auth, error) {
	var hello wire.Hello
	if err := wire.ReadJSONLine(rw, &hello); err != nil {
		return hello, Auth{}, err
	}
	var (
		auth Auth
		err  error
	)
	token := cfg.Token
	tokenOK := tokenShown(hello, token, fp, cfg.Identity.Fingerprint)
	nodeOK := false
	if !tokenOK && cfg.NodeTokens != nil && cfg.AuthorizeNode != nil && ValidName(hello.Node) {
		for _, t := range cfg.NodeTokens(hello.Node) {
			if tokenShown(hello, t, fp, cfg.Identity.Fingerprint) {
				token, nodeOK = t, true
				break
			}
		}
	}
	mine := ours(cfg.Version)
	windowErr := wire.CheckWindow(cfg.Name, mine, hello.Node, hello.Version)
	switch {
	case !ValidName(hello.Node):
		err = fmt.Errorf("bad node name %.70q: use 1-%d letters, digits, '.', '_' or '-'", hello.Node, MaxNameLen)
	case hello.Node == cfg.Name:
		err = errors.New("node name must differ from this node's")
	case windowErr != nil:
		err = windowErr
	case nodeOK:
		auth, err = cfg.AuthorizeNode(hello, fp, token)
	default:
		auth, err = cfg.Authorize(hello, fp, tokenOK)
	}
	if err != nil {
		_ = wire.WriteJSONLine(rw, wire.HelloReply{Error: err.Error()})
		return hello, auth, err
	}
	reply := wire.HelloReply{Version: mine, Node: cfg.Name, STUN: auth.STUN}
	if tokenOK || nodeOK {
		reply.Proof = proof(token, "server", fp, cfg.Identity.Fingerprint)
	}
	return hello, auth, wire.WriteJSONLine(rw, reply)
}

// Probe runs a TLS handshake over conn without verifying it and returns the
// server's fingerprint, for pairing. It closes conn.
func Probe(ctx context.Context, conn net.Conn) (string, error) {
	tc := tls.Client(conn, &tls.Config{InsecureSkipVerify: true, CurvePreferences: clientCurves})
	defer func() { _ = tc.Close() }()
	_ = tc.SetDeadline(deadline(ctx))
	if err := tc.HandshakeContext(ctx); err != nil {
		return "", err
	}
	certs := tc.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return "", errors.New("no certificate")
	}
	return Fingerprint(certs[0].Raw), nil
}

// DialTCP connects to addr and runs a client handshake. When addr names
// a host rather than an IP, it sends that name (ClientConfig.ServerName).
func DialTCP(ctx context.Context, addr string, cfg ClientConfig) (*Peer, error) {
	if cfg.ServerName == "" {
		cfg.ServerName = hostName(addr)
	}
	conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("connect %s: %w", addr, err)
	}
	return Client(ctx, conn, cfg)
}

// Listen accepts TCP connections on ln and runs a server handshake on each,
// calling onPeer in its own goroutine, until ctx is done. Closing the
// sessions onPeer receives is onPeer's job. When ctx ends it aborts the
// handshakes still running and returns once each has finished, so onPeer
// is never called after Listen returns.
func Listen(ctx context.Context, ln net.Listener, cfg ServerConfig, onPeer func(*Peer)) error {
	stop := context.AfterFunc(ctx, func() { _ = ln.Close() })
	defer stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("accept: %w", err)
		}
		wg.Go(func() {
			abort := context.AfterFunc(ctx, func() { _ = c.Close() })
			p, err := Server(c, cfg)
			if !abort() {
				if err == nil {
					_ = p.Close()
				}
				return
			}
			if err == nil {
				onPeer(p)
			}
		})
	}
}

// deadline is ctx's deadline, or handshakeTimeout from now if it has none.
func deadline(ctx context.Context) time.Time {
	if dl, ok := ctx.Deadline(); ok {
		return dl
	}
	return time.Now().Add(handshakeTimeout)
}

// short is the start of a fingerprint, for messages.
func short(fp string) string {
	if len(fp) > 16 {
		return fp[:16]
	}
	return fp
}

// hostName is addr's host when it is a name rather than an IP, else "".
func hostName(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || net.ParseIP(strings.Trim(host, "[]")) != nil {
		return ""
	}
	return host
}

// reachedAs is a client's server name as a host name a node may be dialed
// by: lowercase, without a trailing dot. It is "" for anything else, and
// for localhost, which names a different machine to every reader.
func reachedAs(name string) string {
	name = strings.TrimSuffix(strings.ToLower(name), ".")
	if name == "" || len(name) > 253 || net.ParseIP(name) != nil || name == "localhost" || strings.HasSuffix(name, ".localhost") {
		return ""
	}
	for _, label := range strings.Split(name, ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return ""
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
				return ""
			}
		}
	}
	return name
}
