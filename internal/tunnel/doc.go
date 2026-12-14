// Package tunnel is an authenticated session between two displacer nodes,
// in which either side opens streams. Each stream starts with a
// wire.Header, and Peer is the session as the rest of displacer sees it.
//
// # Identities
//
// Every node has an Identity: a self-signed certificate made on first use.
// Nodes recognize each other by its Fingerprint, pinned when they pair or
// join a hub, rather than by a certificate authority.
//
// # Handshake
//
// The handshake runs over any connection: a TCP socket, or a stream relayed
// by another node. TLS 1.3 is always end to end between the two nodes, each
// presenting its Identity. The client checks the server's certificate
// against the pinned fingerprint. The server takes any client certificate
// and lets its ServerConfig.Authorize decide what the client may do.
//
// After TLS the client sends a wire.Hello with its node name, and the
// server answers with a wire.HelloReply. Both carry the sender's
// wire.Version, and either side refuses a peer it shares no protocol level
// with.
//
// # Tokens
//
// Tokens never cross the wire. A node that knows the other's token proves
// it with an HMAC of both certificates' fingerprints, keyed by the token,
// and the server answers with its own. A node met by trust on first use
// (pairing, joining a hub) that doesn't know the token learns nothing it
// could present elsewhere, since the proof names its own certificate and
// not the real node's. It can't pass for the real node either, because it
// can't answer. The server still accepts a token sent in the clear
// (wire.Hello.Token) from an older client, and never sends one.
//
// # Sessions
//
// A direct or relayed link runs yamux over the TLS connection. A
// hole-punched link runs QUIC instead, over the UDP path ICE found: TLS 1.3
// inside QUIC with the same certificates and fingerprint checks, the same
// Hello on the first stream, then one QUIC stream per displacer stream.
// Each QUIC stream has its own flow control and loss recovery, so a lost
// packet or a busy download holds up only its own stream.
package tunnel
