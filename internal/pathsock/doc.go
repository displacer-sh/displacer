// Package pathsock is the path layer under a link's QUIC connection.
//
// A link between two nodes that both have wire.FeatLinkQUIC runs one QUIC
// connection, and QUIC runs over a [Conn]: a net.PacketConn with one fixed
// peer. Underneath, Conn sends each datagram over the best path it knows to
// the other node, and takes the other node's datagrams from any path:
//
//   - relay: datagrams framed on a stream relayed by the hub or a laptop.
//     It's there from the start, so the link is up as soon as the relay is.
//   - direct: UDP to an address of the other node that answered a ping: its
//     own address, the public one its NAT gave it, an IPv6 address, or a
//     port found by many-ports punching.
//
// QUIC never sees a path change, so moving between paths keeps every
// stream. A packet lost in a switch is a lost packet, which QUIC resends.
//
// # Discovery
//
// Each end tells the other its candidates and its NAT kind (wire.PathInfo)
// over a control stream the caller runs. Both then ping every candidate.
// Pings and pongs carry an HMAC under a key both ends export from their QUIC
// connection's TLS session, so nothing unauthenticated ever moves the path.
// A pong names the address the ping came from, so each end also learns how
// the other sees it. The link takes the answering path with the shortest
// round trip, and falls back to the relay when it stops hearing from it.
//
// # Hard NATs
//
// A NAT that maps each destination to its own random port (an AWS NAT
// Gateway) can't be reached at the port STUN saw. When one end is behind
// such a NAT and the other isn't, the hard end opens many sockets and pings
// the easy end's public address from each, while the easy end pings random
// ports of the hard end's address. The first ping that gets through opens
// both NATs for that pair of ports (manyports.go).
//
// # Sharing the socket
//
// Pings, STUN and QUIC share each UDP socket. A path packet starts with a
// zero byte and a magic, which QUIC never sends (QUIC always sets the fixed
// bit, 0x40, in its first byte), and STUN is told apart by its magic cookie.
package pathsock
