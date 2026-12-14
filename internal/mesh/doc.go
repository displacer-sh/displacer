// Package mesh connects displacer nodes to each other.
//
// A node is a laptop, an agent on a server, a hub or a control plane. Each
// node runs one [Mesh], which keeps one link per node it talks to. A link
// holds one or more tunnel sessions, each over a [Path]:
//
//   - direct: TCP to an address where the other node listens;
//   - relay: a stream relayed by a third node (a hub or a laptop), with
//     the two ends running their own TLS handshake through it, so the relay
//     only ever sees ciphertext;
//   - p2p: QUIC over a UDP path that ICE found by hole punching, set up
//     over a relayed session.
//
// New streams use the best session (direct, then p2p, then relay). A link
// this node opens is kept up by a goroutine that redials with backoff,
// upgrades a relayed session to a hole-punched one when it can, and closes
// superseded sessions once they're idle. A link that's down remembers why
// ([Attempt]) so every surface that shows a node can say what went wrong.
//
// Who may do what is decided when a session is accepted and again per
// stream. At the handshake, a node is admitted by the token it proves, a
// team credential, a certificate pinned on one of this node's links, or (on
// a hub) the certificate its name is pinned to. The admission gives the
// session a kind (KindController, KindMember, KindPeer and so on). Per
// stream, the kind limits which operations it may open: a controller may
// use the whole runtime, an introduced peer may only dial services of the
// owners who introduced it, and a hub may do nothing but relay. A name
// is held by one certificate at a time, so a node can't take over another
// node's streams by claiming its name.
//
// A hub also keeps [Pins] (the certificate each member name first
// registered with), optional per-node one-time [NodeTokens], and answers
// STUN ([ServeSTUN]) so nodes behind NAT learn their public address for
// hole punching.
package mesh
